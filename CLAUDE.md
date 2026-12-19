## Shell output hygiene
- Keep build, test, install, and log output concise so large outputs don't accumulate in context.
- Prefer quiet/summary flags when available (quiet mode, short status, compact diffs, limited log counts).
- For potentially verbose commands, write full output to a temp log and show only errors/tail while preserving the real exit code:
  - Bash: `cmd > /tmp/last.log 2>&1; rc=$?; if [ $rc -ne 0 ]; then grep -inE 'error|fail|exception' /tmp/last.log | head -n 30; echo '---'; tail -n 60 /tmp/last.log; else tail -n 20 /tmp/last.log; fi; exit $rc`
  - PowerShell: redirect to `$env:TEMP\last.log`, preserve `$LASTEXITCODE`, and print only matching error lines + tail.
- Never dump whole logs, lockfiles, minified bundles, or large generated files into stdout; search or read only the specific line range needed.
