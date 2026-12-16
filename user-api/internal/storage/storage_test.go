package storage

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalPutGetDelete(t *testing.T) {
	dir := t.TempDir()
	st, err := NewLocal(dir)
	if err != nil {
		t.Fatalf("NewLocal: %v", err)
	}
	ctx := context.Background()
	key := "assets/user-1/file.png"
	payload := []byte("hello-storage-bytes")

	if err := st.Put(ctx, key, bytes.NewReader(payload), int64(len(payload)), "image/png"); err != nil {
		t.Fatalf("Put: %v", err)
	}
	rc, err := st.Get(ctx, key)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	got, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("payload mismatch: %q", got)
	}
	// Overwrite works (atomic rename).
	payload2 := []byte("second-version")
	if err := st.Put(ctx, key, bytes.NewReader(payload2), int64(len(payload2)), "image/png"); err != nil {
		t.Fatalf("Put overwrite: %v", err)
	}
	rc, _ = st.Get(ctx, key)
	got, _ = io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(got, payload2) {
		t.Fatalf("overwritten payload mismatch: %q", got)
	}

	if err := st.Delete(ctx, key); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := st.Get(ctx, key); err == nil {
		t.Fatal("Get after Delete should fail")
	}
	// Deleting a missing key is not an error.
	if err := st.Delete(ctx, key); err != nil {
		t.Fatalf("Delete missing: %v", err)
	}
	// No leftover temp files.
	entries, _ := os.ReadDir(filepath.Join(dir, "assets", "user-1"))
	for _, e := range entries {
		if e.Name() != "file.png" {
			t.Fatalf("unexpected leftover file %q", e.Name())
		}
	}
}

func TestLocalRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	st, err := NewLocal(dir)
	if err != nil {
		t.Fatalf("NewLocal: %v", err)
	}
	ctx := context.Background()
	badKeys := []string{
		"",
		"/absolute/path",
		"../escape.png",
		"a/../../escape.png",
		"a//b.png",
		"a/./b.png",
		"a\\b.png",
		"a/\x00b.png",
	}
	for _, key := range badKeys {
		if err := st.Put(ctx, key, bytes.NewReader([]byte("x")), 1, "image/png"); err == nil {
			t.Errorf("Put(%q) should be rejected", key)
		}
		if _, err := st.Get(ctx, key); err == nil {
			t.Errorf("Get(%q) should be rejected", key)
		}
		if err := st.Delete(ctx, key); err == nil {
			t.Errorf("Delete(%q) should be rejected", key)
		}
	}
}

func TestNewSelectsDriver(t *testing.T) {
	if _, err := New(context.Background(), Options{Driver: "local", LocalDir: t.TempDir()}); err != nil {
		t.Fatalf("local driver: %v", err)
	}
	if _, err := New(context.Background(), Options{Driver: "nope"}); err == nil {
		t.Fatal("expected error for unsupported driver")
	}
}

func TestValidateKey(t *testing.T) {
	good := []string{"a", "assets/u/f.png", "a-b_c.d/e"}
	for _, k := range good {
		if err := ValidateKey(k); err != nil {
			t.Errorf("ValidateKey(%q) = %v", k, err)
		}
	}
}
