# Silo NFO tag sync

Work in progress. This repository does not yet contain an installable Silo
plugin, catalog, release workflow, or synchronization. Do not rely on it for
parental controls.

The intended integration reads movie and series NFO tags without modifying
the NFO and replaces the corresponding Silo custom tags after scans. Missing
or unreadable NFOs must never be treated as an instruction to clear tags.

The current reader accepts UTF-8 XML only. Silo accepts additional NFO
encodings and formatting, which must be accounted for before use.

Run the tests with `go test ./...`.
