package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/memory-co/agentuse/internal/clientprofile"
	"gopkg.in/yaml.v3"
)

type settings struct {
	Profile    string   `yaml:"profile"`
	Binding    string   `yaml:"-"`
	WindowMiB  int      `yaml:"stream_window_mib"`
	MaxStreams int      `yaml:"max_streams"`
	Forwards   forwards `yaml:"forwards"`
}

type settingsLoader struct {
	path     string
	defaults settings
	flags    *flag.FlagSet
}

func (l settingsLoader) load() (settings, error) {
	cfg := l.defaults
	cfg.Forwards = nil
	if l.path != "" {
		file, err := os.Open(l.path)
		if err != nil {
			return settings{}, err
		}
		defer file.Close()
		const limit = 64 << 10
		raw, err := io.ReadAll(io.LimitReader(file, limit+1))
		if err != nil {
			return settings{}, err
		}
		if len(raw) > limit {
			return settings{}, errors.New("proxy configuration exceeds 64 KiB")
		}
		dec := yaml.NewDecoder(bytes.NewReader(raw))
		dec.KnownFields(true)
		if err := dec.Decode(&cfg); err != nil {
			return settings{}, err
		}
		if err := dec.Decode(new(any)); err != io.EOF {
			return settings{}, errors.New("expected a single YAML configuration document")
		}
		if cfg.Forwards == nil {
			return settings{}, errors.New("configuration requires forwards; use forwards: {} to turn them all off")
		}
	}
	l.flags.Visit(func(option *flag.Flag) {
		switch option.Name {
		case "profile":
			cfg.Profile = l.defaults.Profile
		case "stream-window-mib":
			cfg.WindowMiB = l.defaults.WindowMiB
		case "max-streams":
			cfg.MaxStreams = l.defaults.MaxStreams
		}
	})
	if l.defaults.Forwards != nil {
		if cfg.Forwards == nil {
			cfg.Forwards = make(forwards)
		}
		maps.Copy(cfg.Forwards, l.defaults.Forwards)
	}
	targets := make(forwards, len(cfg.Forwards))
	for name, target := range cfg.Forwards {
		if err := targets.Set(name + "=" + target); err != nil {
			return settings{}, fmt.Errorf("invalid forward %q: %w", name, err)
		}
	}
	cfg.Forwards = targets
	if cfg.Profile == "" || (len(targets) == 0 && l.path == "") {
		return settings{}, errors.New("registered profile and a configuration file or --forward are required")
	}
	if !strings.HasSuffix(cfg.Profile, ".yaml") {
		if !clientprofile.ValidName(cfg.Profile) {
			return settings{}, errors.New("expected a profile name or YAML path")
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return settings{}, err
		}
		cfg.Profile = filepath.Join(home, ".agentuse", "profiles", cfg.Profile+".yaml")
	}
	return cfg, nil
}

type forwardSource struct {
	current atomic.Pointer[forwards]
	changed chan struct{}
}

func newForwardSource(targets forwards) *forwardSource {
	source := &forwardSource{changed: make(chan struct{}, 1)}
	source.current.Store(&targets)
	return source
}

func (s *forwardSource) watch(ctx context.Context, loader settingsLoader, initial settings) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var lastError string
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			candidate, err := loader.load()
			if err == nil && !candidate.sameStartup(initial) {
				err = errors.New("profile and stream limits require a proxy restart")
			}
			if err != nil {
				if err.Error() != lastError {
					log.Printf("keeping the last valid proxy configuration: %v", err)
					lastError = err.Error()
				}
				continue
			}
			lastError = ""
			if maps.Equal(*s.current.Load(), candidate.Forwards) {
				continue
			}
			s.current.Store(&candidate.Forwards)
			select {
			case s.changed <- struct{}{}:
			default:
			}
		}
	}
}

func (cfg settings) sameStartup(other settings) bool {
	return cfg.Profile == other.Profile &&
		cfg.WindowMiB == other.WindowMiB && cfg.MaxStreams == other.MaxStreams
}
