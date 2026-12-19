package test

import (
	"context"
	"github.com/memory-co/agentuse/internal/identity"
	"github.com/memory-co/agentuse/internal/securews"
	"path/filepath"
	"testing"
	"time"

	"github.com/memory-co/agentuse/internal/testdb"

	agentuse "github.com/memory-co/agentuse/sdk/golang"
	"github.com/memory-co/agentuse/server/internal/database"
	"github.com/memory-co/agentuse/server/internal/security"
	"github.com/memory-co/agentuse/server/internal/service"
	clientservice "github.com/memory-co/agentuse/server/internal/service/client"
)

// newService 开一个内存库，测试结束时关掉。时钟每读一次走一秒，按时间排序的结果是确定的。
func newService(t *testing.T) *service.Service {
	t.Helper()
	driver, dsn := testdb.Config(t)
	db, err := database.OpenConfig(database.Config{Driver: driver, DSN: dsn})
	var s *service.Service
	if err == nil {
		s = service.New(db)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	now := time.Unix(1_000_000, 0)
	s.Now = func() time.Time { now = now.Add(time.Second); return now }
	material, err := security.NewMaterial(s.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ConfigureSecurity(service.SecurityConfig{}, material); err != nil {
		t.Fatal(err)
	}
	return s
}

// registered 建一台已注册的 device,并上报 harnesses。
func registered(t *testing.T, s *service.Service, u agentuse.User, name string, harnesses ...string) agentuse.Device {
	t.Helper()
	ctx := context.Background()
	d, err := s.ClientService.CreateDevice(ctx, u.ID, name)
	if err != nil {
		t.Fatal(err)
	}
	if d, err = enrollDevice(t, s, d.SetupToken, name); err != nil {
		t.Fatal(err)
	}

	var rep []clientservice.ReportedHarness
	for _, h := range harnesses {
		rep = append(rep, clientservice.ReportedHarness{Name: h})
	}
	if _, err := s.ClientService.DeviceConnected(ctx, d, rep); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestOpenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.db")
	s, err := service.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	u, _, _, err := s.UserService.CreateUser(ctx, "u1", "alice", "alice@example.test", agentuse.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()

	// 重开：数据还在，内置 harness 重复写入不报错
	s, err = service.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got, err := s.UserService.GetUser(ctx, u.ID); err != nil || got.Name != "alice" {
		t.Fatalf("reopen: %v %+v", err, got)
	}
	hs, _ := s.ClientService.ListHarnesses(ctx, u)
	if len(hs) != 0 {
		t.Fatalf("unreported harnesses after reopen: %+v", hs)
	}
}

func enrollDevice(t *testing.T, s *service.Service, token, name string, serial ...string) (agentuse.Device, error) {
	t.Helper()
	credentials, err := securews.ImportDeviceKey(token)
	if err != nil {
		t.Fatal(err)
	}
	policy := securews.Policy{ServerNonce: "test enrollment"}
	sn := "machine-" + identity.HashSecret(token)[:24]
	if len(serial) > 0 {
		sn = serial[0]
	}
	proof, err := credentials.EnrollmentProof(policy, name, securews.Enrollment{SN: sn})
	if err != nil {
		t.Fatal(err)
	}
	return s.ClientService.Enroll(context.Background(), policy, proof)
}
