# Contributing to installer

Create a branch from the latest `main`. Keep each pull request focused on one change. Include the steps to reproduce a bug and a regression test when possible.

Run `make check` with Go, Python 3 and ShellCheck. Run `make release-doctor` for release script changes. Test installation in a disposable home.

Run `git diff --check`, sign off your commits with `git commit -s` and describe the checks you ran in your pull request. Use synthetic examples and remove personal paths, run data and credentials from logs and screenshots.

For a suspected security issue, contact the maintainers privately before sharing details in a public issue.
