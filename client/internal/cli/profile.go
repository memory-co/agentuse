package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/memory-co/agentuse/client/internal/service/endpoint"
	"github.com/memory-co/agentuse/client/internal/service/setting"
	"github.com/memory-co/agentuse/internal/command"
	"github.com/memory-co/agentuse/internal/workspace"
)

func runProfile(args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		fmt.Println("agentuse client profile list | rename NAME NEW_NAME  (子命令可在名称前加 --config DIR)")
		return nil
	}
	fs := command.NewFlags("agentuse client profile " + args[0])
	path := fs.String("config", endpoint.DefaultPath(), "Profile 目录")
	if err := command.Parse(fs, args[1:]); err != nil {
		return err
	}
	s := endpoint.Service{Path: *path}
	settings, err := setting.New(filepath.Join(filepath.Dir(*path), "setting.yaml"))
	if err != nil {
		return err
	}
	cfg := settings.Get()
	switch {
	case args[0] == "list" && fs.NArg() == 0:
		profiles, err := s.Registrations()
		if err != nil {
			return err
		}
		rows := [][]string{{"PROFILE", "SERVER", "NAMESPACE", "SELECTED", "CLIENT"}}
		for _, p := range profiles {
			rows = append(rows, []string{p.Name, p.ServerURL, workspace.OrDefault(p.WorkspaceID), strconv.FormatBool(cfg.Selects(p.Name)), p.DeviceID})
		}
		command.PrintTable(os.Stdout, rows)
		return nil
	case args[0] == "rename" && fs.NArg() == 2:
		old, next := fs.Arg(0), fs.Arg(1)
		if err = s.RenameProfile(old, next); err != nil {
			return err
		}
		changed := false
		rename := func(names []string) {
			for i, name := range names {
				if name == old {
					names[i] = next
					changed = true
				}
			}
		}
		if cfg.Profiles != nil {
			rename(*cfg.Profiles)
		}
		rename(cfg.DisableDevicePorts)
		if changed {
			if err = settings.Save(cfg); err != nil {
				if rollback := s.RenameProfile(next, old); rollback != nil {
					return fmt.Errorf("save settings: %v, restore profile: %w", err, rollback)
				}
				return err
			}
		}
	default:
		return command.UsageErr("请使用 agentuse client profile list 或 rename NAME NEW_NAME")
	}
	fmt.Println("Profile 已更新，重启 Client 后生效。")
	return nil
}
