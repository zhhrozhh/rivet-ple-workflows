package pleworkflows

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"

	engine "github.com/zhhrozhh/rivet-engine"
)

func TestVisualReviewRequiresDeliveredPixelsAndLaterObservation(t *testing.T) {
	ctx := context.Background()
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte("pixels")))
	v := visualView{Label: "page 1/1", View: "overview", SHA256: sum, Path: "/tmp/job/previews/a/" + sum + ".png"}
	req := assignment{Outputs: []artifact{{Path: "/tmp/result.pdf"}}}
	req.ID = "a"
	good := false
	changed := false
	recorded := false
	base := engine.ToolLoop{Execute: func(_ context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
		switch name {
		case "prepare_views":
			return json.Marshal(map[string]interface{}{"source": req.Outputs[0].Path, "views": []visualView{v}})
		case "read_file":
			if !good {
				return json.RawMessage(`{"content":[{"type":"text","text":"image unavailable"}]}`), nil
			}
			if changed {
				return json.RawMessage(`{"content":[{"type":"image","mimeType":"image/png","data":"b3RoZXI="}]}`), nil
			}
			return json.RawMessage(`{"content":[{"type":"image","mimeType":"image/png","data":"cGl4ZWxz"}]}`), nil
		case "exec":
			recorded = true
			return json.RawMessage(`{"exit_code":0}`), nil
		}
		return nil, fmt.Errorf("unexpected tool %s", name)
	}}
	l := base
	l.Model = func(context.Context, string, []engine.Tool, []engine.Result) (engine.ModelStep, error) {
		return engine.ModelStep{Text: "ok"}, nil
	}
	_, check, err := visualChecks(ctx, &base, &l, req, "/tmp/job")
	if err != nil {
		t.Fatal(err)
	}
	args := json.RawMessage(`{"index":0}`)
	note := json.RawMessage(`{"index":0,"observation":"Labels visible"}`)
	if _, e := l.Call(ctx, "inspect_view", args); e == nil {
		t.Fatal("accepted a text receipt")
	}
	good = true
	changed = true
	if _, e := l.Call(ctx, "inspect_view", args); e == nil {
		t.Fatal("accepted changed image")
	}
	changed = false
	raw, e := l.Call(ctx, "inspect_view", args)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = l.Call(ctx, "record_view", note); e == nil {
		t.Fatal("premature observation")
	}
	_, e = l.Model(ctx, "", nil, []engine.Result{{Invocation: engine.Invocation{Name: "inspect_view", Args: args}, Value: raw}})
	if e != nil || check() == nil {
		t.Fatal("missing observation should block")
	}
	if _, e = l.Call(ctx, "record_view", note); e != nil {
		t.Fatal(e)
	}
	if e = check(); e != nil || !recorded {
		t.Fatal(e, recorded)
	}
}
