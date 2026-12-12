# Third-Party Notices

## Upstream Lua (reference and test material only)

During development, differential testing, and conformance testing, this
project uses the official Lua implementation and test suite distributed by
PUC-Rio:

- Source: https://www.lua.org/ftp/lua-5.4.9.tar.gz
- Tests: https://www.lua.org/tests/lua-5.4.9-tests.tar.gz
- License: MIT-style "Lua License", Copyright (C) 1994-2026 Lua.org, PUC-Rio.
  Full notice text appears in the header of every upstream source file
  (e.g. `src/lua.h`) and is reproduced in this repo's `LICENSE` footer.
- Verification record (URLs, SHA256, build parameters):
  [docs/compatibility/upstream.md](docs/compatibility/upstream.md).

The reference build lives **outside** this repository
(`~/code/lua-ref/`, see `scripts/setup-reference.sh`) and is used only for
development-time testing (differential runs, official test suite, bytecode
generation/inspection). **No upstream Lua C source code is incorporated into
the production Go code of this project.** Behavior is derived from the Lua
5.4 reference manual and verified empirically against the reference.

Upstream test scripts retained for conformance testing are marked as such
where vendored and keep their upstream copyright notices.

## Go standard library

golua54 depends only on the Go standard library in production code. The Go
standard library is distributed under the BSD 3-Clause License, Copyright
the Go Authors. See https://go.dev/LICENSE for details.

## Development tooling (CI only)

- `staticcheck` / `golangci-lint` (if/when adopted; tracked in docs/TASKS.md)
  — MIT License, see respective repositories. Not required to build or test
  the project with plain `go` commands.

## No other third-party code

As of this notice, the repository contains no other third-party code. Any
future dependency must record necessity and license here before merging.