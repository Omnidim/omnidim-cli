# OmniDimension CLI

Build voice AI agents and make phone calls from your terminal.

## Make your first call

1. Install it on macOS or Linux:

   ```bash
   curl -fsSL https://raw.githubusercontent.com/Omnidim/omnidim-cli/main/script/install.sh | sh
   ```

   On Windows, download the zip from [releases](https://github.com/Omnidim/omnidim-cli/releases). With Go installed, run `go install github.com/Omnidim/omnidim-cli/cmd/omnidim@latest`.

2. Set it up. This signs you in with a key from [API management](https://omnidim.io/api-management), connects your coding agents, and offers a first call to your own phone:

   ```bash
   omnidim setup
   ```

3. Call someone. The transcript appears when the call ends:

   ```bash
   omnidim agents list
   omnidim call +15551234567 --agent-id 123
   ```

## Find a command

Every operation in the [public API](https://docs.omnidim.io/docs/api-reference) is a command.

```bash
omnidim commands
omnidim bulk-calls --help
omnidim bulk-calls create --help
```

## Use it in scripts and coding agents

| To do this | Use |
|---|---|
| Sign in without a prompt | `OMNIDIM_API_KEY` |
| Get the full answer as JSON | `--json` |
| Keep only some fields | `--fields id,name` |
| See the request and send nothing | `--dry-run` |
| Delete without the question | `--yes` |
| Send a whole request from a file | `--data @request.json` |
| Send text from a file | `--flag @notes.txt` |
| Send a file as Base64 | `--file fileb://guide.pdf` |
| Start a campaign from a spreadsheet | `--contact-list @people.csv` |
| Connect your coding agents | `omnidim setup agent` |

| Exit code | Meaning |
|---|---|
| 0 | It worked |
| 1 | The API refused, or did not answer |
| 2 | Not signed in |
| 3 | Wrong input |
| 4 | A delete was not confirmed |

If something looks wrong, run `omnidim doctor`.

## Contribute

See [CONTRIBUTING.md](CONTRIBUTING.md). Report a security problem as [SECURITY.md](SECURITY.md) describes.
