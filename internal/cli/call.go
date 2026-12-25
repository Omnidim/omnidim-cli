package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Omnidim/omnidim-cli/internal/api"
	"github.com/Omnidim/omnidim-cli/internal/catalog"
	"github.com/Omnidim/omnidim-cli/internal/exit"
)

var pollEvery = 4 * time.Second

func (a *app) call() *cobra.Command {
	var agentID, fromNumberID, context string
	var noWait bool
	var timeout time.Duration
	command := &cobra.Command{
		Use: "call <phone-number>", Short: "Call someone with one of your agents, then show the transcript",
		Long: "Call someone with one of your agents, wait for the call to end, then show the transcript.",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 {
				return exit.Input("give one phone number, such as +15551234567", "")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			op, ok := a.catalog.Find("dispatchCall")
			if !ok {
				return fmt.Errorf("this version cannot place calls")
			}
			if agentID == "" {
				chosen, err := a.chooseAgent(cmd.Context())
				if err != nil {
					return err
				}
				agentID = chosen
			}
			generated := &cobra.Command{}
			in := addInputs(generated, op)
			values := map[string]string{"to-number": args[0], "agent-id": agentID, "from-number-id": fromNumberID, "call-context": context}
			for name, value := range values {
				if value == "" {
					continue
				}
				if err := generated.Flags().Set(name, value); err != nil {
					return err
				}
			}
			built, err := a.build(op, nil, in)
			if err != nil {
				return err
			}
			raw, err := a.run(cmd.Context(), built)
			if err != nil || raw == nil {
				return err
			}
			var started struct {
				RequestID json.Number `json:"requestId"`
			}
			if err := json.Unmarshal(raw, &started); err != nil || started.RequestID == "" {
				return a.print(op, raw)
			}
			if noWait {
				return a.print(op, raw)
			}
			return a.waitForCall(cmd.Context(), args[0], started.RequestID.String(), timeout)
		},
	}
	command.Flags().StringVar(&agentID, "agent-id", "", "the agent that makes the call")
	command.Flags().StringVar(&fromNumberID, "from-number-id", "", "the id of your number to call from")
	command.Flags().StringVar(&context, "call-context", "", "details for the agent, as JSON or @file.json")
	command.Flags().BoolVar(&noWait, "no-wait", false, "return as soon as the call is placed")
	command.Flags().DurationVar(&timeout, "timeout", 15*time.Minute, "how long to wait for the call to end")
	return command
}

type bot struct {
	ID   json.Number `json:"id"`
	Name string      `json:"name"`
}

func (a *app) fetchBots(ctx context.Context, client *api.Client) ([]bot, error) {
	var found struct {
		Bots []bot `json:"bots"`
	}
	err := a.fetch(ctx, client, "listAgents", url.Values{"pagesize": {"20"}}, &found)
	return found.Bots, err
}

func (a *app) chooseAgent(ctx context.Context) (string, error) {
	if !a.Interactive || a.dryRun {
		return "", exit.Input("missing --agent-id", "See your agents with `omnidim agents list`.")
	}
	client, err := a.client()
	if err != nil {
		return "", err
	}
	bots, err := a.fetchBots(ctx, client)
	if err != nil {
		return "", err
	}
	if len(bots) == 0 {
		return "", exit.Input("you have no agents yet", "Create one with `omnidim agents create --help`, or at https://omnidim.io.")
	}
	ids := make([]string, len(bots))
	for i, bot := range bots {
		ids[i] = bot.ID.String()
		a.note("%s  %s", ids[i], safe(bot.Name))
	}
	answer, err := a.ask("Which agent should call? Id: ")
	if err != nil {
		return "", err
	}
	if !slices.Contains(ids, answer) {
		return "", exit.Input(fmt.Sprintf("%q is not in the list", answer), "Nothing was sent.")
	}
	return answer, nil
}

func (a *app) waitForCall(ctx context.Context, number, requestID string, timeout time.Duration) error {
	client, err := a.client()
	if err != nil {
		return err
	}
	op, _ := a.catalog.Find("listCallLogs")
	a.note("Calling %s. Ctrl+C stops waiting, not the call.", safe(number))
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		record, err := a.findCall(ctx, client, op, number, requestID)
		if err != nil && (ctx.Err() != nil || !exit.From(err).Passing) {
			return a.stillRunning(err, number)
		}
		if record != nil {
			return a.printCall(record)
		}
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.Canceled) {
				return a.stillRunning(exit.Stopped(), number)
			}
			return a.stillRunning(&exit.Error{Code: exit.APIError, Message: "the call has not ended yet"}, number)
		case <-time.After(pollEvery):
		}
	}
}

func (a *app) stillRunning(err error, number string) error {
	failure := *exit.From(err)
	failure.Hint = "The call was placed. Do not place it again. See it with `omnidim calls list-logs --to-number " + number + "`."
	return &failure
}

func (a *app) findCall(ctx context.Context, client *api.Client, op catalog.Operation, number, requestID string) (map[string]any, error) {
	var answer map[string]any
	if err := a.fetch(ctx, client, op.ID, url.Values{"to_number": {number}, "pagesize": {"20"}}, &answer); err != nil {
		return nil, err
	}
	records, _ := listed(op, answer)
	for _, record := range records {
		if callRequestID(record["call_request_id"]) == requestID && hasEnded(record["call_status"]) {
			return record, nil
		}
	}
	return nil, nil
}

func callRequestID(value any) string {
	if object, ok := value.(map[string]any); ok {
		value = object["id"]
	}
	return scalar(value)
}

var stillGoing = []string{"", "registered", "ringing", "initiated", "queued", "in-progress", "in_progress"}

func hasEnded(status any) bool {
	text, isText := status.(string)
	return isText && !slices.Contains(stillGoing, text)
}

var speakers = strings.NewReplacer("\nLLM: ", "\nAgent   ", "\nUser: ", "\nPerson  ", "\nuser: ", "\nPerson  ")

func (a *app) printCall(record map[string]any) error {
	if a.json {
		return a.printJSON(record)
	}
	id := scalar(record["id"])
	result := safe(scalar(record["call_status"]))
	if seconds, err := strconv.ParseFloat(scalar(record["total_call_duration_seconds"]), 64); err == nil {
		whole := int(math.Round(seconds))
		result += fmt.Sprintf(", %d:%02d", whole/60, whole%60)
	}
	fmt.Fprintf(a.Out, "Call %s: %s\n", id, result)
	if text := transcript(safe(scalar(record["call_conversation"]))); text != "" && text != "no" {
		fmt.Fprintf(a.Out, "\n%s\n", speakers.Replace("\n" + strings.TrimSpace(text))[1:])
	}
	a.note("\nMore: omnidim calls get-log %s", id)
	return nil
}
