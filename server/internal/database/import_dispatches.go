package database

import (
	"encoding/json"

	"gorm.io/gorm"

	"github.com/memory-co/agentuse/server/internal/database/models"
)

// A frozen dispatch can be replayed on reconnect. Never sign old claims
// against today's key, or let an unresolvable ticket block later deliveries.
// Undispatched work and inputs already accepted by a Run stay untouched.
func retireLegacyDispatches(tx *gorm.DB) error {
	tq := MessageTargets(tx, "m", "t")
	var pending []struct{ ID, AgentID string }
	if err := tx.Table(tq.From).Select("m.id," + tq.Key + " AS agent_id").Where(tq.Pending).Where(tq.Dispatched).Scan(&pending).Error; err != nil {
		return err
	}
	for _, item := range pending {
		var msg models.Message
		if err := tx.Select("agent_targets").Take(&msg, "id=?", item.ID).Error; err != nil {
			return err
		}
		var targets map[string]map[string]json.RawMessage
		if err := json.Unmarshal([]byte(msg.AgentTargets), &targets); err != nil {
			return err
		}
		target := targets[item.AgentID]
		if raw := target["access_claims"]; raw != nil {
			var claims map[string]json.RawMessage
			if err := json.Unmarshal(raw, &claims); err != nil {
				return err
			}
			if claims["credential_generation"] != nil {
				delete(target, "access_claims")
				target["error"] = json.RawMessage(`{"error":"Client 授权方式已升级，请确认任务状态后重新发送"}`)
				data, err := json.Marshal(targets)
				if err != nil {
					return err
				}
				if err := tx.Model(&models.Message{}).Where("id=?", item.ID).UpdateColumn("agent_targets", string(data)).Error; err != nil {
					return err
				}
			}
		}
	}
	return nil
}
