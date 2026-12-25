# OmniDimension CLI

[![Latest release](https://img.shields.io/github/v/release/Omnidim/omnidim-cli)](https://github.com/Omnidim/omnidim-cli/releases/latest)
[![Tests](https://github.com/Omnidim/omnidim-cli/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Omnidim/omnidim-cli/actions/workflows/ci.yml)
[![MIT license](https://img.shields.io/github/license/Omnidim/omnidim-cli)](LICENSE)

Build voice AI agents and make phone calls from your terminal.

<img src="docs/images/setup.gif" width="720" alt="A terminal runs the install command. It downloads the CLI, signs in with an API key, adds OmniDimension to four coding agents, places a first call and prints the transcript. The account and the call are samples.">

## Make your first call

1. Install it on macOS or Linux. It then signs you in with a key from [API management](https://omnidim.io/api-management), connects your coding agents, and offers a first call to your own phone:

   ```bash
   curl -fsSL https://omnidim.io/install | sh
   ```

   On Windows, download the zip from [releases](https://github.com/Omnidim/omnidim-cli/releases). With Go installed, run `go install github.com/Omnidim/omnidim-cli/cmd/omnidim@latest`. Then run `omnidim setup`.

2. Call someone. The transcript appears when the call ends:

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
| Install without the setup questions | `OMNIDIM_NO_SETUP=1` before `sh` |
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
| 1 | The API refused or did not answer, or a call did not end within 15 minutes |
| 2 | Not signed in |
| 3 | Wrong input |
| 4 | A delete was not confirmed |
| 130 | You stopped it with Ctrl+C |

After exit code 1, check your [call logs](https://docs.omnidim.io/docs/dashboard-guides/recent-calls) before you call again. The first
call may have gone through, and a second one costs money.

If something looks wrong, run `omnidim doctor`.

## Contribute

See [CONTRIBUTING.md](CONTRIBUTING.md). Report a security problem as [SECURITY.md](SECURITY.md) describes.
