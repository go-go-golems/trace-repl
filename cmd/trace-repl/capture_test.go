package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

// serve on a capture: no repository, no plugin, the archive in /info, and a
// session that answers the generic API without PicoCalc globals.
func TestServeACaptureWithoutPlugins(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	service, err := newService(ctx, settings{Archive: "../../pkg/tracearchive/testdata/capture-sum", Repo: t.TempDir(), Results: t.TempDir()}, zerolog.Nop())
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close(context.Background())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- serveListener(ctx, ln, service, zerolog.Nop()) }()
	base := "http://" + ln.Addr().String()
	resp, err := http.Get(base + "/info")
	if err != nil {
		t.Fatal(err)
	}
	var info struct {
		Archive struct {
			Format   string   `json:"format"`
			Variants []string `json:"variants"`
			Name     string   `json:"name"`
		} `json:"archive"`
		Plugins     []string `json:"plugins"`
		DeviceStudy any      `json:"deviceStudy"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if info.Archive.Format != "trace-repl-capture/v1" || strings.Join(info.Archive.Variants, ",") != "wasm32-o2,x86_64-o2" ||
		len(info.Plugins) != 0 || info.DeviceStudy != nil || !strings.HasPrefix(info.Archive.Name, "sum-fixture") {
		t.Fatalf("info %+v", info)
	}
	resp, err = http.Post(base+"/sessions", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	var session struct{ ID string }
	if err := json.NewDecoder(resp.Body).Decode(&session); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	resp, err = http.Post(base+"/sessions/"+session.ID+"/eval", "application/json",
		strings.NewReader(`{"source":"[typeof compiler, a.variant(\"x86_64-o2\").function(\"sum_squares\").passes(\"middle\").length > 10]"}`))
	if err != nil {
		t.Fatal(err)
	}
	var cell struct {
		OK    bool  `json:"ok"`
		Value []any `json:"value"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&cell); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !cell.OK || cell.Value[0] != "undefined" || cell.Value[1] != true {
		t.Fatalf("cell %+v", cell)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestSplitShell(t *testing.T) {
	got, err := splitShell(`-I inc -DNAME="a b" -DV=\"x\" 'single quoted' plain\ space`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"-I", "inc", "-DNAME=a b", `-DV="x"`, "single quoted", "plain space"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("%q", got)
	}
	if _, err := splitShell(`"open`); err == nil {
		t.Fatal("accepted an open quote")
	}
}
