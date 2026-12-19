package hub

import (
	"testing"

	"github.com/memory-co/agentuse/internal/protocol"
	agentuse "github.com/memory-co/agentuse/sdk/golang"
)

func TestContainerSerialFollowsAuthenticatedRegistration(t *testing.T) {
	first, second := agentuse.Device{ID: "dev_a1", SN: "container-a1"}, agentuse.Device{ID: "dev_b2", SN: "container-b2"}
	msg := protocol.Message{Containerized: true, SN: "host-123"}
	a, b := deviceSnapshot(first, msg), deviceSnapshot(second, msg)
	if a.SN != first.SN || b.SN != second.SN {
		t.Fatal("container serials must use the authenticated registration")
	}
	msg.SN = b.SN
	if deviceSnapshot(first, msg).SN != a.SN {
		t.Fatal("a reported SN changed the container identity")
	}
	msg.Containerized = false
	msg.SN = "  Container:dev_b2 "
	if deviceSnapshot(first, msg).SN != a.SN {
		t.Fatal("machine claimed a reserved serial")
	}
}
