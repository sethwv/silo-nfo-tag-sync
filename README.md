# Silo NFO Tag Sync

Experimental Silo plugin that copies `<tag>` values from movie and series
NFOs to Silo's custom tags. It does not modify NFO files.

**Do not rely on this plugin as the sole parental-control boundary.** A new
title can be accessible before it is synchronized. Failed reads, missed
events, a stopped plugin, inaccessible shares or API failures can delay sync.
Validate with a restricted profile and use library access or rating limits as
an independent control.

The NFO is authoritative: when writes are enabled, all existing Silo custom
tags on a matched title are replaced, including tags added manually in Silo.
A valid NFO with no tags clears the title's custom tags. Missing, malformed,
unreadable, oversized or symlinked NFOs are not treated as empty. When several
sidecars for one title are found, their tags must agree. Writes are disabled
by default.

## Install from a catalog

After a release is published, add this URL under **Admin > Integrations >
Plugins > Repositories**:

```
https://github.com/sethwv/silo-nfo-tag-sync/releases/latest/download/catalog.json
```

This URL does not work until a release exists. The release workflow builds
Linux amd64 and arm64 binaries and publishes a catalog with SHA-256 checksums.
To publish, open **Actions > Build release > Run workflow**, then choose
**Major**, **Minor**, or **Patch**. The workflow finds the highest stable
`vX.Y.Z` tag and increments it. With no tags, the starting version is
`v0.0.0`, so choose Minor for an initial `v0.1.0`. It builds the default
branch and creates the Git tag and release. A GitHub
repository alone is not a Silo plugin catalog. An uploaded file does not get
automatic catalog updates.

## Configuration

1. Use a test server and back up its database. Install the plugin.
2. Create an unscoped **administrator account** API key. It grants broad
   access, so protect it and use TLS or a trusted local connection. Configure
   the Silo URL reachable from the plugin process and the key in the plugin
   settings. Never commit the key.
3. Run **Start NFO tag sync** under **Admin > Server > Scheduled Tasks** with
   **Enable tag replacement** off. Open **NFO Tag Sync Status** in the admin
   navigation or plugin detail page to see the actual phase, counts, and
   result. Check the plugin log for proposed tag values. Silo bounds manually
   started plugin task calls to 10 seconds, so the task starts background work
   and its completion does not indicate reconciliation has completed.
4. Check the intended titles and profile restrictions. Enable tag replacement
   only after checking the dry run. Run again and verify both added and
   removed tags with a restricted profile.

The plugin reacts to `scan.completed` events and also reconciles every
15 minutes by default, to catch missed events and titles matched after a scan.
It lists the complete enabled video catalog on each run. Requests are paced
and rate-limited reads retry with a bounded wait. If Silo continues to rate
limit catalog reads, the run stops before changing any tags. Metadata writes
are not automatically retried. Large libraries can take several minutes.
The Silo process
must be able to read media paths exactly as returned by its API. Use a single
Silo API server: cross-node synchronization and ordering are not coordinated.
The API account must be able to read each title's custom tags; titles the
account cannot read are skipped.

The status page reports the state held by the current plugin process. It
does not retain previous results across plugin restarts. A waiting filesystem
operation may not respond immediately to cancellation; the status page keeps
showing its last known phase while it waits.

## Supported layouts and limits

- A movie uses `<video basename>.nfo`, or `movie.nfo` if its folder is
  associated with one catalog title and contains one recognized video file.
  Multi-version folders need a basename NFO for each video.
- A series uses `tvshow.nfo` in an episode folder, or its parent when the
  episode folder is named `Season 01` or `Specials`, when that folder is
  associated with only one series. Deeper layouts and other season folder
  naming conventions are not supported.
- Only UTF-8 XML is accepted, with an exact `<movie>` or `<tvshow>` root.
  Filenames are case-sensitive. Other NFO encodings and naming rules that
  Silo itself accepts are not supported by this plugin.
- Only movies and series are updated. Multiple NFOs for one title must agree.
  Items without a usable NFO keep their current custom tags.
- This plugin does not configure profiles, apply leaving-soon overlays, or
  watch NFO files itself.

## Development

Run `go test ./...`. Build a binary for the server's platform, for example
`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o bin/plugin .`.

The Silo API and SDK are pre-release and can change. The plugin has not yet
been verified against a live Silo server. Review logs and validate with test
data before installing it on a production server.
