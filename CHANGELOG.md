# Changelog

## [0.4.0](https://github.com/Omnidim/omnidim-cli/compare/v0.3.0...v0.4.0) (2026-12-31)


### Added

* continue from the install into setup ([#17](https://github.com/Omnidim/omnidim-cli/issues/17)) ([20b1950](https://github.com/Omnidim/omnidim-cli/commit/20b19500afbd6879747b7c6bfc8449b7f39c60fb))
* update commands from the API definition ([#19](https://github.com/Omnidim/omnidim-cli/issues/19)) ([d30a277](https://github.com/Omnidim/omnidim-cli/commit/d30a277e9e02b9e1d150dd60ce6ae042cedc6d73))

## [0.3.0](https://github.com/Omnidim/omnidim-cli/compare/v0.2.0...v0.3.0) (2026-12-25)


### Added

* show each coding agent as setup adds it ([#15](https://github.com/Omnidim/omnidim-cli/issues/15)) ([25d775f](https://github.com/Omnidim/omnidim-cli/commit/25d775f715c9372bc24110fd6c7707630c8413ca))

## [0.2.0](https://github.com/Omnidim/omnidim-cli/compare/v0.1.1...v0.2.0) (2026-12-25)


### Added

* show the download as the logo lighting up ([#12](https://github.com/Omnidim/omnidim-cli/issues/12)) ([a570b36](https://github.com/Omnidim/omnidim-cli/commit/a570b36cfd32be35d96cf9b86bcdf08690a2351c))


### Fixed

* let setup sign in when OMNIDIM_API_KEY holds an old key ([#13](https://github.com/Omnidim/omnidim-cli/issues/13)) ([dde3c9c](https://github.com/Omnidim/omnidim-cli/commit/dde3c9cd0241f457f76a5138a15654349f15f78c))

## [0.1.1](https://github.com/Omnidim/omnidim-cli/compare/v0.1.0...v0.1.1) (2026-12-25)


### Fixed

* keep the saved key during a dry run ([#4](https://github.com/Omnidim/omnidim-cli/issues/4)) ([132ec47](https://github.com/Omnidim/omnidim-cli/commit/132ec4704c7cbbfb0f7882b72b04893a74a2cf04))
* report a sign-in that logout cannot read in a dry run ([#9](https://github.com/Omnidim/omnidim-cli/issues/9)) ([0294749](https://github.com/Omnidim/omnidim-cli/commit/029474982d537270ccbe6b353ad0a041827a7c02))

## 0.1.0 (2026-12-25)


### Added

* a command for every operation in the public API
* `omnidim setup`: sign in, connect your coding agents and make a first call
* `omnidim call`: call someone with one of your agents, then read the transcript
* `omnidim setup agent`: add OmniDimension's skills and tools to Claude Code, Codex, Gemini CLI, Grok Build, Hermes Agent, OpenCode, Cursor, Windsurf and VS Code
