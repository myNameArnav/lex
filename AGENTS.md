# Working on lex

- Run the Go tests with `scripts/test.sh`, not `go test -race ./...`: it runs the same tests for less than half the CPU, shares compiled code between worktrees and waits for other runs on this machine. While you iterate, name the package: `scripts/test.sh ./internal/api -run TestScreen`.
- Don't add `-count=1` unless you are chasing a flaky test. It throws away the results of packages you didn't touch.
- On a small machine such as a Raspberry Pi, don't run the whole suite or build images. Push the branch and let the pull request's checks run them.
- Stop servers and browsers you started once you're done with them.
- [CONTRIBUTING.md](CONTRIBUTING.md) has the other checks and the code layout. For UI changes, also read [web/AGENTS.md](web/AGENTS.md).
