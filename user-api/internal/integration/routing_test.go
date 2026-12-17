package integration

import (
	"net/http"
	"testing"

	"mlrunai/user-api/internal/service"
)

func TestSupplierRouting(t *testing.T) {
	e := newTestEnv(t)
	token, u := e.signup("routing@example.com")
	e.mustGrant(u.ID, 200000, "routing-grant")
	version := e.versionID("gpt-image-1")
	a := e.bind(version, "openai_images", "https://a.invalid", "", nil, "up-a")
	b := e.bind(version, "openai_images", "https://b.invalid", "", nil, "up-b")
	update := func(sql, id string) {
		t.Helper()
		if _, err := e.Pool.Exec(e.ctx(), sql, id); err != nil {
			t.Fatal(err)
		}
	}
	task := func() string {
		t.Helper()
		var task service.Task
		e.createTask(token, map[string]any{"model_version_id": version, "prompt": "routing"}).expect(t, http.StatusCreated).decode(t, &task)
		var got bindingFixture
		if err := e.Pool.QueryRow(e.ctx(), "SELECT supplier_id::text,channel_id::text,provider_binding_id::text FROM tasks WHERE id=$1", task.ID).Scan(&got.SupplierID, &got.ChannelID, &got.BindingID); err != nil {
			t.Fatal(err)
		}
		if got != a && got != b {
			t.Fatalf("inconsistent route: %+v", got)
		}
		e.cancelTask(token, task.ID).expect(t, http.StatusOK)
		return got.SupplierID
	}
	update("UPDATE model_bindings SET weight=300 WHERE id=$1", b.BindingID)
	seen := map[string]bool{}
	for i := 0; i < 100 && len(seen) < 2; i++ {
		seen[task()] = true
	}
	if len(seen) != 2 {
		t.Fatal("equal priority must include both suppliers")
	}
	update("UPDATE channels SET priority=20 WHERE id=$1", a.ChannelID)
	if task() != a.SupplierID {
		t.Fatal("channel tier ignored")
	}
	update("UPDATE model_bindings SET priority=11 WHERE id=$1", b.BindingID)
	if task() != b.SupplierID {
		t.Fatal("binding override ignored")
	}
	update("UPDATE channels SET enabled=false WHERE id=$1", b.ChannelID)
	if task() != a.SupplierID {
		t.Fatal("disabled channel selected")
	}
	update("UPDATE suppliers SET status='disabled' WHERE id=$1", a.SupplierID)
	if catalogVersion(t, e, "gpt-image-1").Available {
		t.Fatal("no eligible supplier")
	}
	e.createTask(token, map[string]any{"model_version_id": version, "prompt": "routing"}).expectErr(t, 422, "MODEL_UNAVAILABLE")
}
