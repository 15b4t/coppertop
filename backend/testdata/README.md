# Test data

The repository does not bundle real board files. Tests that need them skip themselves when the files are
missing. To run them, download a few permissively licensed open-source boards (pinned by commit and
SHA-256):

```bash
./scripts/fetch-test-boards.sh
```

The files land in `backend/testdata/boards/`, which is gitignored. See `docs/test-boards.md` for the sources
and licenses.
