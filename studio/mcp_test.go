package studio

import (
	"bytes"
	"encoding/json"
	"github.com/hashrock/nanovid-go/editor"
	"github.com/hashrock/nanovid-go/model"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

type mcpClient struct {
	t   *testing.T
	tt  *ui.Tester
	url string
	id  int
}

// call は MCP の要求を送り、返事が来るまで画面のスレッドを回す（道具は画面のスレッドで走る）。
func (c *mcpClient) call(method string, params any) map[string]any {
	c.t.Helper()
	c.id++
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": c.id, "method": method, "params": params})
	done := make(chan map[string]any, 1)
	go func() {
		resp, err := http.Post(c.url, "application/json", bytes.NewReader(body))
		if err != nil {
			done <- map[string]any{"transport": err.Error()}
			return
		}
		defer resp.Body.Close()
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		done <- out
	}()
	for range 6000 {
		select {
		case out := <-done:
			if out["transport"] != nil || out["error"] != nil {
				c.t.Fatalf("%s: %v", method, out)
			}
			return out["result"].(map[string]any)
		default:
			c.tt.Advance(5 * time.Millisecond)
			time.Sleep(2 * time.Millisecond)
		}
	}
	c.t.Fatalf("%s: 返事が来ない", method)
	return nil
}

func (c *mcpClient) tool(name string, args map[string]any) (string, bool) {
	c.t.Helper()
	r := c.call("tools/call", map[string]any{"name": name, "arguments": args})
	content := r["content"].([]any)
	first := content[0].(map[string]any)
	isErr, _ := r["isError"].(bool)
	if first["type"] == "image" {
		return first["mimeType"].(string), isErr
	}
	return first["text"].(string), isErr
}

func TestMCP(t *testing.T) {
	st, tt := sampleStudio(t)
	url, err := SharedMCP().StartOn("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer SharedMCP().Stop()
	SharedMCP().Attach(st)
	c := &mcpClient{t: t, tt: tt, url: url}

	init := c.call("initialize", map[string]any{"protocolVersion": "2025-06-18"})
	if init["protocolVersion"] != "2025-06-18" {
		t.Errorf("initialize: %v", init)
	}
	tools := c.call("tools/list", nil)["tools"].([]any)
	if len(tools) < 20 {
		t.Errorf("道具が %d 個", len(tools))
	}

	var proj map[string]any
	out, _ := c.tool("get_project", nil)
	json.Unmarshal([]byte(out), &proj)
	tracks := proj["tracks"].([]any)
	if len(tracks) != 4 || proj["output_range"].(map[string]any)["end"].(float64) != 6 {
		t.Fatalf("get_project: %s", out)
	}
	tmpl := proj["text_templates"].([]any)[0].(map[string]any)["id"].(string)

	out, isErr := c.tool("add_text_clip", map[string]any{"start": 6, "duration": 2, "template_id": tmpl, "props": map[string]any{"text": "AI が置いた"}})
	if isErr {
		t.Fatalf("add_text_clip: %s", out)
	}
	var added map[string]string
	json.Unmarshal([]byte(out), &added)
	cl := st.St.Clip(added["clip_id"])
	if cl == nil || cl.Content.Text.Props["text"].String != "AI が置いた" || !near(st.St.Project.ContentEnd(), 8) {
		t.Fatalf("テキストが置かれていない: %s", out)
	}
	if out, isErr := c.tool("set_text_props", map[string]any{"clip_ids": []string{added["clip_id"]}, "props": map[string]any{"nope": 1}}); !isErr || !strings.Contains(out, "has no prop") {
		t.Errorf("無い prop を言わない: %s", out)
	}
	if out, isErr := c.tool("set_clip_properties", map[string]any{"clip_ids": []string{added["clip_id"]}, "opacity": 0.5, "rotation": 90}); isErr || cl == nil {
		t.Errorf("set_clip_properties: %s", out)
	}
	if c := st.St.Clip(added["clip_id"]); !near(c.Opacity, 0.5) || !near(c.Transform.Rotation*2, 3.141592653589793) {
		t.Errorf("属性が変わっていない: %+v", c)
	}
	c.tool("undo", nil)
	if !near(st.St.Clip(added["clip_id"]).Opacity, 1) {
		t.Error("undo で戻らない")
	}
	if out, isErr := c.tool("split_clips", map[string]any{"time": 7}); isErr || !strings.Contains(out, "new_clip_ids") {
		t.Errorf("split_clips: %s", out)
	}
	if out, _ := c.tool("seek", map[string]any{"time": 2.5}); !near(st.St.Playhead, 2.5) {
		t.Errorf("seek: %s", out)
	}
	if mime, isErr := c.tool("render_frame", map[string]any{"time": 1, "max_width": 320}); isErr || mime != "image/jpeg" {
		t.Errorf("render_frame: %s", mime)
	}
	if out, isErr := c.tool("set_output_range", map[string]any{"start": 1, "end": 3}); isErr || !strings.Contains(out, `"auto": false`) {
		t.Errorf("set_output_range: %s", out)
	}
	if out, isErr := c.tool("move_clip", map[string]any{"clip_id": "nope", "start": 1}); !isErr {
		t.Errorf("無いクリップを言わない: %s", out)
	}
	if _, isErr := c.tool("no_such_tool", nil); !isErr {
		t.Error("知らない道具を言わない")
	}
	if out, isErr := c.tool("export_recordings", map[string]any{"folder": t.TempDir()}); !isErr || !strings.Contains(out, "no recordings") {
		t.Errorf("録音が無ければ言う: %s", out)
	}
	// 録音を 1 つ置いて、書き出す
	rec, _ := st.St.RecordingPath(time.Now())
	tone := ""
	for _, a := range st.St.Project.Assets {
		if a.Kind == model.AssetAudio {
			tone = a.Resolve(st.St.Base)
		}
	}
	data, _ := os.ReadFile(tone)
	os.WriteFile(rec, data, 0o644)
	a, err := editor.Probe(rec)
	if err != nil {
		t.Fatal(err)
	}
	st.St.PlaceRecording(a, 0)
	if out, _ := c.tool("get_project", nil); !strings.Contains(out, `"recording": true`) {
		t.Errorf("get_project に録音の印: %s", out)
	}
	dir := t.TempDir()
	if out, isErr := c.tool("export_recordings", map[string]any{"folder": dir}); isErr || !strings.Contains(out, dir) {
		t.Errorf("export_recordings: %s", out)
	}
	if out, isErr := c.tool("export_recordings", map[string]any{"asset_ids": []string{"nope"}, "folder": dir}); !isErr || !strings.Contains(out, "not a recording") {
		t.Errorf("録音でない ID を言う: %s", out)
	}
}
