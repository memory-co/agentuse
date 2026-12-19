package cli

import (
	"fmt"
	"os"
	"strconv"

	"github.com/memory-co/agentuse/client/internal/service/endpoint"
	"github.com/memory-co/agentuse/internal/command"
	"github.com/memory-co/agentuse/internal/workspace"
)

func runProfile(args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		fmt.Println("agentuse profile list | enable NAME | disable NAME | rename NAME NEW_NAME  (子命令可在名称前加 --config DIR)")
		return nil
	}
	fs := command.NewFlags("agentuse profile " + args[0])
	path := fs.String("config", endpoint.DefaultPath(), "Profile 目录")
	if err := command.Parse(fs, args[1:]); err != nil {
		return err
	}
	s := endpoint.Service{Path: *path}
	var err error
	switch {
	case args[0] == "list" && fs.NArg() == 0:
		profiles, err := s.Registrations()
		if err != nil {
			return err
		}
		rows := [][]string{{"PROFILE", "SERVER", "NAMESPACE", "ENABLED", "CLIENT"}}
		for _, p := range profiles {
			rows = append(rows, []string{p.Name, p.ServerURL, workspace.OrDefault(p.WorkspaceID), strconv.FormatBool(p.Enabled), p.DeviceID})
		}
		command.PrintTable(os.Stdout, rows)
		return nil
	case (args[0] == "enable" || args[0] == "disable") && fs.NArg() == 1:
		enabled := args[0] == "enable"
		err = s.ConfigureProfile(fs.Arg(0), fs.Arg(0), &enabled)
	case args[0] == "rename" && fs.NArg() == 2:
		err = s.ConfigureProfile(fs.Arg(0), fs.Arg(1), nil)
	default:
		return command.UsageErr("请使用 agentuse profile list、enable NAME、disable NAME 或 rename NAME NEW_NAME")
	}
	if err == nil {
		fmt.Println("Profile 已更新，重启 Client 后生效。")
	}
	return err
}
