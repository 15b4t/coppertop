package session

import "errors"

// ErrSaveVerifyFailed maps to ERROR{code: "SAVE_VERIFY_FAILED", fatal:
// false}: the write-then-read-back-then-reparse verify
// step (now cmd/server's verifyBlob, see
// docs/architecture/storage-and-revisions.md's "The core model:
// content-addressed blobs + event-sourced revisions") found the written
// bytes didn't match what was meant to be written, or didn't re-parse
// cleanly.
var ErrSaveVerifyFailed = errors.New("session: save verify failed")
