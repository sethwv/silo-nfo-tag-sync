package main

import (
	"context"
	_ "embed"
	"log"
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
	mu      sync.Mutex
	url     string
	key     string
	profile string
	write   bool
	running bool
	pending bool
}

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
		p.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		err := client.Run(ctx)
		cancel()
		if err != nil {
			log.Printf("NFO tag sync failed: %v", err)
		}
	}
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
	}, sdkruntime.WithConfigure(p.configure))
}
