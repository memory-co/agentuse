package cli

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/service/setting"
)

func runDatabase(args []string) error {
	if len(args) < 2 || (args[0] != "export-v1" && args[0] != "import-v2") || args[1] == "" {
		return errors.New("用法 agentuse-server database export-v1|import-v2 迁移包.zip [-db 路径]（请先停服）")
	}
	cfg, err := setting.LoadStartup(args[2:])
	if err != nil {
		return err
	}
	if args[0] == "export-v1" {
		if err = database.ExportV1(context.Background(), cfg.Database, args[1]); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "已导出 v1 数据库。迁移包包含凭据和服务端密钥，请妥善保管。附件和归档文件需单独备份。")
		return nil
	}
	if err = database.ImportV2(context.Background(), cfg.Database, args[1]); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "已导入 v2 数据库。启动前请确认文件存储和密钥配置与原部署一致。")
	return nil
}
