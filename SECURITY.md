# Security policy

## Report a vulnerability

Email `security@omnidim.io` with a description, the steps to reproduce it and the output of `omnidim --version`. Do not open a public issue.

## Where your key is kept

`omnidim login` saves your API key in `~/.config/omnidim/credentials`, readable only by your user. `OMNIDIM_API_KEY` is used first when it is set.

## Supported versions

Only the latest version receives security fixes.
