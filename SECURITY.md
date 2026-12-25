# Security policy

## Report a vulnerability

[Report it on GitHub](https://github.com/Omnidim/omnidim-cli/security/advisories/new), where only we can read it, or email `security@omnidim.io` with a description, the steps to reproduce it and the output of `omnidim --version`. Do not open a public issue.

## Where your key is kept

`omnidim login` saves your API key in `~/.config/omnidim/credentials`, readable only by your user. `OMNIDIM_API_KEY` is used first when it is set.

## Supported versions

Only the latest version receives security fixes.
