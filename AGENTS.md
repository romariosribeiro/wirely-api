# Wirely API

## Test cleanup

Remove temporary files and directories created by each test as soon as that
test finishes, including on failure or cancellation. Register cleanup before
writing files. Use `t.TempDir()` or `t.Cleanup()` in Go, `finally` in scripts,
or an exit trap in shell commands.

Keep test artifacts in a dedicated temporary directory. Verify cleanup and
report any leftovers. Preserve pre-existing files, shared caches, production
data, backups, and requested deliverables.
