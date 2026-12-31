package main

import (
	"context"
	_ "embed"
	"html/template"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	sdkruntime "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtime"

	"silo-nfo-tag-sync/internal/syncer"
)

//go:embed manifest.json
var manifestJSON []byte

var version string

type plugin struct {
	pluginv1.UnimplementedEventConsumerServer
	pluginv1.UnimplementedScheduledTaskServer
	pluginv1.UnimplementedHttpRoutesServer
	mu      sync.Mutex
	url     string
	key     string
	profile string
	write   bool
	running bool
	pending bool
	status  syncStatus
}

type syncStatus struct {
	State    string
	Started  time.Time
	Finished time.Time
	DryRun   bool
	Pending  bool
	Progress syncer.Progress
	Error    string
}

var statusPage = template.Must(template.New("status").Parse(`<!doctype html>
<html><head><meta charset="utf-8"><meta http-equiv="refresh" content="5">
<title>NFO Tag Sync</title><style>body{font:16px system-ui;max-width:60rem;margin:2rem auto;padding:0 1rem;line-height:1.5}dt{font-weight:bold;margin-top:1rem}pre{white-space:pre-wrap;overflow-wrap:anywhere}</style></head>
<body><h1>NFO Tag Sync status</h1>
{{if not .State}}<p>No run has started since this plugin process started. Previous results are not retained.</p>{{else}}
<dl><dt>State</dt><dd>{{.State}}{{if .Pending}} (another run is queued){{end}}</dd>
<dt>Mode</dt><dd>{{if .DryRun}}Dry run{{else}}Tag replacement enabled{{end}}</dd>
<dt>Started</dt><dd>{{.Started.Format "2006-01-02 15:04:05 MST"}}</dd>
{{if not .Finished.IsZero}}<dt>Finished</dt><dd>{{.Finished.Format "2006-01-02 15:04:05 MST"}}</dd>{{end}}
<dt>Phase</dt><dd>{{.Progress.Phase}}{{if .Progress.Total}}: {{.Progress.Done}} / {{.Progress.Total}}{{else if .Progress.Done}}: {{.Progress.Done}} items{{end}}</dd>
<dt>Titles with usable sidecars</dt><dd>{{.Progress.Matched}}</dd>
<dt>Titles changed{{if .DryRun}} or proposed{{end}}</dt><dd>{{.Progress.Changed}}</dd>
<dt>Errors</dt><dd>{{.Progress.Failed}}</dd></dl>
{{if .Error}}<h2>Run error</h2><pre>{{.Error}}</pre>{{end}}{{end}}
<p>This page refreshes every five seconds. The scheduled task starts the work; its status does not represent the sync. This page is local to the running plugin process.</p></body></html>`))

func (p *plugin) configure(_ context.Context, entries []*pluginv1.ConfigEntry) error {
	var baseURL, key, profile string
	var write bool
	for _, entry := range entries {
		if entry.GetKey() == "connection" {
			baseURL = strings.TrimSpace(entry.GetValue().GetFields()["url"].GetStringValue())
			key = strings.TrimSpace(entry.GetValue().GetFields()["api_key"].GetStringValue())
			profile = strings.TrimSpace(entry.GetValue().GetFields()["profile_id"].GetStringValue())
			write = entry.GetValue().GetFields()["enable_writes"].GetBoolValue()
		}
	}
	p.mu.Lock()
	p.url, p.key, p.profile, p.write = baseURL, key, profile, write
	p.mu.Unlock()
	return nil
}

// Enqueue coalesces bursts of scan events. The periodic task repairs missed
// events and catches matches which finish after a scan.
func (p *plugin) enqueue() {
	p.mu.Lock()
	p.pending = true
	if p.running {
		p.mu.Unlock()
		return
	}
	p.running = true
	p.mu.Unlock()
	go p.work()
}

func (p *plugin) work() {
	for {
		p.mu.Lock()
		if !p.pending {
			p.running = false
			p.mu.Unlock()
			return
		}
		p.pending = false
		client := syncer.Client{BaseURL: p.url, Token: p.key, Profile: p.profile, Write: p.write}
		p.status = syncStatus{State: "running", Started: time.Now(), DryRun: !p.write, Progress: syncer.Progress{Phase: "Starting"}}
		p.mu.Unlock()
		client.Report = func(progress syncer.Progress) {
			p.mu.Lock()
			p.status.Progress = progress
			p.mu.Unlock()
		}
		log.Printf("NFO tag sync started (dry_run=%t)", !client.Write)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		err := client.Run(ctx)
		cancel()
		p.mu.Lock()
		p.status.Finished = time.Now()
		if err != nil {
			p.status.State = "failed"
			p.status.Error = err.Error()
			if len(p.status.Error) > 2000 {
				p.status.Error = p.status.Error[:2000] + " (truncated; see server logs)"
			}
		} else {
			p.status.State = "completed"
		}
		p.mu.Unlock()
		if err != nil {
			log.Printf("NFO tag sync failed: %v", err)
		} else {
			log.Printf("NFO tag sync completed")
		}
	}
}

func (p *plugin) Handle(_ context.Context, req *pluginv1.HandleHTTPRequest) (*pluginv1.HandleHTTPResponse, error) {
	if req.GetMethod() != http.MethodGet || req.GetPath() != "/status" {
		return &pluginv1.HandleHTTPResponse{StatusCode: http.StatusNotFound}, nil
	}
	p.mu.Lock()
	current := p.status
	current.Pending = p.pending
	p.mu.Unlock()
	var body strings.Builder
	if err := statusPage.Execute(&body, current); err != nil {
		return nil, err
	}
	return &pluginv1.HandleHTTPResponse{
		StatusCode: http.StatusOK,
		Headers:    map[string]string{"Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store"},
		Body:       []byte(body.String()),
	}, nil
}

func (p *plugin) HandleEvent(_ context.Context, req *pluginv1.HandleEventRequest) (*pluginv1.HandleEventResponse, error) {
	if req.GetEventName() == "scan.completed" {
		p.enqueue()
	}
	return &pluginv1.HandleEventResponse{}, nil
}

func (p *plugin) Run(_ context.Context, _ *pluginv1.RunScheduledTaskRequest) (*pluginv1.RunScheduledTaskResponse, error) {
	p.enqueue()
	return &pluginv1.RunScheduledTaskResponse{}, nil
}

func main() {
	p := &plugin{}
	sdkruntime.ServeManifestWithOptions(manifestJSON, version, sdkruntime.CapabilityServers{
		EventConsumer: p,
		ScheduledTask: p,
		HttpRoutes:    p,
	}, sdkruntime.WithConfigure(p.configure))
}
