package db

import (
	"errors"
	"testing"
	"time"

	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func TestTransferPersistenceAndPurge(t *testing.T) {
	path := t.TempDir() + "/history.db"
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	n, err := s.CreateNodeDirect(model.Node{Name: "test"}, "node-test")
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.UpdateNodeRegistration(n.ID, protocol.NodeRegisterPayload{Name: "test", WakeTargets: []protocol.WakeTarget{{MAC: "02:01:02:03:04:05", IP: "192.168.2.12", Broadcast: "192.168.3.255"}}, TransferPort: 18914, UDPPort: 18912, LANToken: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	n, err = s.GetNode(n.ID)
	if err != nil || len(n.WakeTargets) != 1 || n.WakeTargets[0].Broadcast != "192.168.3.255" || n.TransferPort != 18914 || n.UDPPort != 18912 || n.LANToken != "test" {
		t.Fatal("registration migration", err)
	}
	now := time.Now()
	item := protocol.TransferItem{ID: "first", NodeID: n.ID, Filename: "a.jpg", CreatedAt: now.UnixMilli(), ExpiresAt: now.Add(protocol.TransferTTL).UnixMilli()}
	if err = s.CreateFileTransfer(item, ""); err != nil {
		t.Fatal(err)
	}
	if err = s.MarkFileTransferCloudReady(item.ID, "a.jpg", "hash", 5); err != nil {
		t.Fatal(err)
	}
	got, p, err := s.GetFileTransfer(item.ID)
	if err != nil || p != "a.jpg" || !got.CloudReady || got.DownloadURL != "/api/v1/transfers/first/download" || got.SizeBytes != 5 || got.SHA256 != "hash" {
		t.Fatal(got, p, err)
	}
	item.ID = "old"
	item.ExpiresAt = now.UnixMilli()
	if err = s.CreateFileTransfer(item, "old.jpg"); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListFileTransfers(n.ID, 0)
	if err != nil || len(list) != 1 || list[0].ID != "first" {
		t.Fatal(list, err)
	}
	paths, err := s.PurgeExpiredFileTransfers(now.UnixMilli())
	if err != nil || len(paths) != 1 || paths[0] != "old.jpg" {
		t.Fatal(paths, err)
	}
	if _, _, err = s.GetFileTransfer("old"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if p, err = s.DeleteFileTransfer("first"); p != "a.jpg" || err != nil {
		t.Fatal(p, err)
	}
	if _, err = s.DeleteFileTransfer("first"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}
