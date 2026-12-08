package studio

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hashrock/nanovid-go/editor"
	"github.com/hashrock/nanovid-go/internal/exportjob"
	"github.com/hashrock/nanovid-go/model"
)

// MCPAddr は AI から操作する MCP サーバの待ち受け（Swift 版と同じ）。127.0.0.1 だけで待つ。
const MCPAddr = "127.0.0.1:47231"

// MCPEndpoint は MCP の入口の URL。
const MCPEndpoint = "http://" + MCPAddr + "/mcp"

var mcpVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

const mcpInstructions = "Nanovid is a video editor. These tools edit the project that is open in the app right now; " +
	"every change shows up on screen immediately and the user can undo it with Cmd+Z. " +
	"Start with get_project to learn the track, clip, asset and template IDs. Times are in seconds " +
	"on the timeline; tracks are listed back to front (later video tracks draw on top)."

// MCPServer は 1 つの編集画面を AI から操作させる、Streamable HTTP の MCP サーバ。
// 道具は画面のスレッドで走らせる（Context.Post）。時間のかかるもの（書き出しなど）は終わりを待つ。
type MCPServer struct {
	mu  sync.Mutex
	st  *Studio
	srv *http.Server
	ln  net.Listener
}

var mcpShared = &MCPServer{}

// SharedMCP はアプリに 1 つの MCP サーバ。
func SharedMCP() *MCPServer { return mcpShared }

// Running は待ち受けているか。
func (m *MCPServer) Running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.srv != nil
}

// Attach は道具が編集する画面を決める（最後に前に出た画面）。
func (m *MCPServer) Attach(st *Studio) {
	m.mu.Lock()
	m.st = st
	m.mu.Unlock()
}

// Detach は画面を閉じたときに外す。
func (m *MCPServer) Detach(st *Studio) {
	m.mu.Lock()
	if m.st == st {
		m.st = nil
	}
	m.mu.Unlock()
}

// Start は MCPAddr で待ち受けを始める。
func (m *MCPServer) Start() error {
	_, err := m.StartOn(MCPAddr)
	return err
}

// StartOn は addr で待ち受けを始め、入口の URL を返す（試験は 127.0.0.1:0 で空いたポートを使う）。
func (m *MCPServer) StartOn(addr string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.srv != nil {
		return "http://" + m.ln.Addr().String() + "/mcp", nil
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return "", fmt.Errorf("%s で待ち受けられない: %w", addr, err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", m.serveHTTP)
	m.ln, m.srv = ln, &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go m.srv.Serve(ln)
	return "http://" + ln.Addr().String() + "/mcp", nil
}

// Stop は待ち受けをやめる。
func (m *MCPServer) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.srv != nil {
		m.srv.Close()
		m.srv, m.ln = nil, nil
	}
}

func (m *MCPServer) studio() *Studio {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.st
}

type rpcMessage struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

func (m *MCPServer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	// ブラウザのページから叩かれないよう、Origin があれば localhost だけを通す。
	if o := r.Header.Get("Origin"); o != "" && !strings.HasPrefix(o, "http://127.0.0.1") && !strings.HasPrefix(o, "http://localhost") {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var msg rpcMessage
	if json.Unmarshal(body, &msg) != nil {
		writeJSON(w, map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "Parse error"}})
		return
	}
	if msg.Method == "" || len(msg.ID) == 0 || string(msg.ID) == "null" {
		w.WriteHeader(http.StatusAccepted) // 通知
		return
	}
	result, rpcErr := m.handle(r.Context(), msg)
	reply := map[string]any{"jsonrpc": "2.0", "id": msg.ID}
	if rpcErr != nil {
		reply["error"] = rpcErr
	} else {
		reply["result"] = result
	}
	writeJSON(w, reply)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func (m *MCPServer) handle(ctx context.Context, msg rpcMessage) (any, map[string]any) {
	var params struct {
		ProtocolVersion string         `json:"protocolVersion"`
		Name            string         `json:"name"`
		Arguments       map[string]any `json:"arguments"`
	}
	json.Unmarshal(msg.Params, &params)
	switch msg.Method {
	case "initialize":
		v := mcpVersions[0]
		if slices.Contains(mcpVersions, params.ProtocolVersion) {
			v = params.ProtocolVersion
		}
		return map[string]any{
			"protocolVersion": v,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "nanovid", "title": "Nanovid", "version": "go"},
			"instructions":    mcpInstructions,
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": toolDefinitions()}, nil
	case "tools/call":
		st := m.studio()
		if st == nil {
			return toolError("No project window is open in Nanovid."), nil
		}
		if params.Arguments == nil {
			params.Arguments = map[string]any{}
		}
		content, err := st.callTool(ctx, params.Name, args(params.Arguments))
		if err != nil {
			return toolError(err.Error()), nil
		}
		return map[string]any{"content": content, "isError": false}, nil
	}
	return nil, map[string]any{"code": -32601, "message": "Method not found: " + msg.Method}
}

func toolError(s string) map[string]any {
	return map[string]any{"content": []any{map[string]any{"type": "text", "text": s}}, "isError": true}
}

// MARK: - 道具の定義

type schema = map[string]any

func str(d string) schema  { return schema{"type": "string", "description": d} }
func num(d string) schema  { return schema{"type": "number", "description": d} }
func intg(d string) schema { return schema{"type": "integer", "description": d} }
func boolean(d string) schema {
	return schema{"type": "boolean", "description": d}
}
func strs(d string) schema {
	return schema{"type": "array", "items": schema{"type": "string"}, "description": d}
}

func tool(name, desc string, props schema, required ...string) schema {
	s := schema{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return schema{"name": name, "description": desc, "inputSchema": s}
}

var propsSchema = schema{"type": "object", "description": "Template prop values by key: strings, numbers, booleans, " +
	"colors as \"#RRGGBB\" or \"#RRGGBBAA\", points as {\"x\":..,\"y\":..}. Null resets a key to the template default.",
	"additionalProperties": true}

func toolDefinitions() []schema {
	return []schema{
		tool("get_project", "Read the project open in Nanovid: canvas, output range, tracks and their clips, imported media assets, "+
			"and text templates (with their editable props). Tracks are listed back to front: later video tracks draw on top of earlier ones. "+
			"All times are in seconds. Call this first to learn the IDs other tools take.", schema{}),
		tool("import_media", "Import video, audio or image files into the project's media library. "+
			"With append_to_timeline, also place each one at the end of a matching track.",
			schema{"paths": strs("Absolute file paths."), "append_to_timeline": boolean("Place the imported media at the end of the timeline. Default false.")},
			"paths"),
		tool("add_media_clip", "Place an imported asset on the timeline. Returns the new clip's ID.",
			schema{"asset_id": str("Asset ID from get_project."), "start": num("Timeline position in seconds."),
				"track_id": str("Target track. Defaults to the backmost track of the matching kind (video or audio) that is free over the clip's time span.")},
			"asset_id", "start"),
		tool("add_text_clip", "Place a text (caption / title) clip that renders through a text template. Returns the new clip's ID.",
			schema{"start": num("Timeline position in seconds."), "duration": num("Length in seconds. Default 3."),
				"template_id": str("Text template ID from get_project. Defaults to the first template."),
				"track_id":    str("Target video track. Defaults to the frontmost video track that is free over the clip's time span."),
				"props":       propsSchema},
			"start"),
		tool("add_track", "Add an empty track. A new video track draws in front of the existing ones. Returns its ID.",
			schema{"kind": schema{"type": "string", "enum": []string{"video", "audio"}}}, "kind"),
		tool("move_clip", "Move a clip to a new start time, optionally onto another track of the same kind.",
			schema{"clip_id": str("Clip ID."), "start": num("New timeline position in seconds."), "track_id": str("Destination track. Defaults to the clip's current track.")},
			"clip_id", "start"),
		tool("trim_clip", "Trim a clip by moving its start and/or end edge on the timeline. Moving the start edge also shifts where the media starts playing. "+
			"Media clips cannot extend past their source.",
			schema{"clip_id": str("Clip ID."), "start": num("New start edge in seconds."), "end": num("New end edge in seconds.")}, "clip_id"),
		tool("split_clips", "Cut clips at a time. Without clip_ids, cuts every clip under that time on unlocked tracks. Returns the IDs of the new right-hand pieces.",
			schema{"time": num("Where to cut, in seconds."), "clip_ids": strs("Only cut these clips.")}, "time"),
		tool("delete_clips", "Delete clips. With ripple, later clips on every track move left to close the gap.",
			schema{"clip_ids": strs("Clip IDs."), "ripple": boolean("Close the gap left behind. Default false.")}, "clip_ids"),
		tool("cut_silence", "Find stretches where nobody is talking in the mixed timeline audio and remove them from every unlocked track, "+
			"closing the gaps (a jump cut). Only the output range is touched. Returns how many seconds were removed. One undo reverts it all.",
			schema{"threshold_db": num("Audio quieter than this counts as silence, in dBFS. Default -40."),
				"min_silence": num("Only remove pauses at least this long, in seconds. Default 0.5."),
				"padding":     num("Keep this much of each pause next to speech, in seconds. Default 0.15.")}),
		tool("set_clip_properties", "Change appearance and sound of clips. Only the given fields change.",
			schema{"clip_ids": strs("Clip IDs."), "name": str("Clip name."), "opacity": num("0 to 1."),
				"volume": num("0 to 1 (can exceed 1 to boost)."), "fade_in": num("Fade-in length in seconds."), "fade_out": num("Fade-out length in seconds."),
				"position": schema{"type": "object", "description": "Offset from the canvas center as a fraction of canvas width (x) and height (y).",
					"properties": schema{"x": schema{"type": "number"}, "y": schema{"type": "number"}}},
				"scale": num("1 is the fitted size."), "rotation": num("Degrees.")},
			"clip_ids"),
		tool("set_text_props", "Override template props (text, colors…) on text clips. Pass null for a key to reset it to the template default.",
			schema{"clip_ids": strs("Text clip IDs."), "props": propsSchema}, "clip_ids", "props"),
		tool("set_output_range", "Set which part of the timeline gets exported. With auto, follow the end of the last clip again.",
			schema{"start": num("Seconds."), "end": num("Seconds."), "auto": boolean("Reset to following the clips.")}),
		tool("set_canvas", "Change output resolution and/or frame rate.",
			schema{"width": intg("Pixels."), "height": intg("Pixels."), "fps": intg("Frames per second.")}),
		tool("seek", "Move the playhead so the user sees that moment in the preview.", schema{"time": num("Seconds.")}, "time"),
		tool("render_frame", "Render one frame of the composition as a JPEG, exactly as it will be exported. Use it to check layout and captions.",
			schema{"time": num("Seconds. Defaults to the playhead."), "max_width": intg("Width of the image in pixels. Default 960.")}),
		tool("undo", "Undo the last edit (the same as Cmd+Z in the app).", schema{}),
		tool("redo", "Redo the last undone edit.", schema{}),
		tool("save_project", "Save the project to its file. A project that was never saved has to be saved from the app first.", schema{}),
		tool("export_video", "Export the output range to an MP4 (or ProRes .mov) file and wait until it is done.",
			schema{"path": str("Destination .mp4 or .mov path (absolute).")}, "path"),
		tool("export_subtitles", "Write the text clips of the output range as a subtitle file. Every text clip on a visible track becomes one cue; "+
			"times are relative to the start of the output range, so they match the exported video.",
			schema{"path": str("Destination file path (absolute)."), "format": schema{"type": "string", "enum": []string{"srt", "vtt"}, "description": "Default srt."}},
			"path"),
		tool("export_recordings", "Copy audio recorded in Nanovid (assets with \"recording\": true in get_project) out of the "+
			"project as WAV files, keeping their file names. Recordings live inside the .nanovid package, "+
			"so this is how to hand them to another app. Existing files are never overwritten; "+
			"a number is appended instead. Returns the paths written.",
			schema{"asset_ids": strs("Recordings to export. Defaults to every recording in the project."),
				"folder": str("Destination folder (absolute). If omitted, Nanovid shows a folder dialog and the user chooses.")}),
	}
}

// MARK: - 引数

type args map[string]any

type failure string

func (f failure) Error() string { return string(f) }

func (a args) has(k string) bool { _, ok := a[k]; return ok && a[k] != nil }

func (a args) num(k string) (float64, error) {
	v, ok := a[k].(float64)
	if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, failure(fmt.Sprintf("%s must be a number.", k))
	}
	return v, nil
}

func (a args) str(k string) (string, error) {
	v, ok := a[k].(string)
	if !ok || v == "" {
		return "", failure(fmt.Sprintf("%s must be a non-empty string.", k))
	}
	return v, nil
}

func (a args) strs(k string) ([]string, error) {
	raw, ok := a[k].([]any)
	if !ok {
		return nil, failure(fmt.Sprintf("%s must be an array of strings.", k))
	}
	var out []string
	for _, v := range raw {
		s, ok := v.(string)
		if !ok {
			return nil, failure(fmt.Sprintf("%s must be an array of strings.", k))
		}
		out = append(out, strings.ToUpper(s))
	}
	return out, nil
}

func (a args) boolean(k string) bool { v, _ := a[k].(bool); return v }

// MARK: - 道具を走らせる

func text(s string) []any { return []any{map[string]any{"type": "text", "text": s}} }

func jsonContent(v any) []any {
	b, _ := json.MarshalIndent(v, "", "  ")
	return text(string(b))
}

// onMain は fn を画面のスレッドで走らせ、終わるのを待つ。fn は終わったら finish を呼ぶ
// （その場でも、時間のかかる作業の後でもよい）。
func (st *Studio) onMain(ctx context.Context, fn func(finish func([]any, error))) ([]any, error) {
	type result struct {
		c   []any
		err error
	}
	ch := make(chan result, 1)
	var once sync.Once
	finish := func(c []any, err error) { once.Do(func() { ch <- result{c, err} }) }
	st.ctx.Post(func() {
		defer func() {
			if r := recover(); r != nil {
				finish(nil, fmt.Errorf("internal error: %v", r))
			}
		}()
		fn(finish)
	})
	select {
	case r := <-ch:
		return r.c, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (st *Studio) callTool(ctx context.Context, name string, a args) ([]any, error) {
	S := st.St
	now := func(fn func() ([]any, error)) ([]any, error) {
		return st.onMain(ctx, func(finish func([]any, error)) { finish(fn()) })
	}
	switch name {
	case "get_project":
		return now(func() ([]any, error) { return jsonContent(st.summary()), nil })
	case "import_media":
		paths, err := a.rawStrs("paths")
		if err != nil {
			return nil, err
		}
		var assets []model.Asset
		for _, p := range paths {
			if !filepath.IsAbs(p) {
				return nil, failure("paths must be absolute: " + p)
			}
			asset, err := editor.Probe(p)
			if err != nil {
				return nil, err
			}
			assets = append(assets, asset)
		}
		return now(func() ([]any, error) {
			got := S.AddAssets(assets)
			out := map[string]any{"assets": assetList(got)}
			if a.boolean("append_to_timeline") {
				out["clip_ids"] = S.AppendAtEnd(got)
			}
			return jsonContent(out), nil
		})
	case "render_frame":
		var req exportjob.Request
		_, err := now(func() ([]any, error) {
			t := S.Playhead
			if a.has("time") {
				v, err := a.num("time")
				if err != nil {
					return nil, err
				}
				t = v
			}
			req = exportjob.Request{Project: S.Project.Clone(), Base: S.Base,
				Frame: S.Project.Canvas.FrameIndex(t) - S.Project.Canvas.FrameIndex(S.Project.OutputStart())}
			if a.has("max_width") {
				w, err := a.num("max_width")
				if err != nil {
					return nil, err
				}
				req.MaxWidth = int(w)
			}
			return nil, nil
		})
		if err != nil {
			return nil, err
		}
		if len(st.o.ExportCommand) == 0 {
			return nil, failure("Rendering is not available in this build.")
		}
		img, warnings, err := exportjob.Still(ctx, st.o.ExportCommand, req)
		if err != nil {
			return nil, err
		}
		out := []any{map[string]any{"type": "image", "data": base64.StdEncoding.EncodeToString(img), "mimeType": "image/jpeg"}}
		if len(warnings) > 0 {
			out = append(out, text("Not drawn: "+strings.Join(warnings, "; "))...)
		}
		return out, nil
	case "cut_silence":
		o := editor.Standard
		for k, p := range map[string]*float64{"threshold_db": &o.ThresholdDB, "min_silence": &o.MinimumSilence, "padding": &o.Padding} {
			if a.has(k) {
				v, err := a.num(k)
				if err != nil {
					return nil, err
				}
				*p = v
			}
		}
		return st.onMain(ctx, func(finish func([]any, error)) {
			st.CutSilence(o, func(removed float64, n int, err error) {
				if err != nil {
					finish(nil, err)
					return
				}
				finish(jsonContent(map[string]any{"removed_seconds": round3(removed), "cuts": n, "duration": round3(S.Project.Duration())}), nil)
			})
		})
	case "export_recordings":
		return now(func() ([]any, error) {
			var ids []string
			if a.has("asset_ids") {
				raw, err := a.rawStrs("asset_ids")
				if err != nil {
					return nil, err
				}
				all := map[string]bool{}
				for _, r := range S.Recordings(nil) {
					all[r.ID] = true
				}
				for _, id := range raw {
					if !all[id] {
						return nil, failure(id + " is not a recording in this project. Recordings are the assets with \"recording\": true in get_project.")
					}
				}
				ids = raw
			}
			if len(S.Recordings(ids)) == 0 {
				return nil, failure("This project has no recordings to export.")
			}
			folder := ""
			if a.has("folder") {
				f, err := a.str("folder")
				if err != nil {
					return nil, err
				}
				if !filepath.IsAbs(f) {
					return nil, failure("folder must be absolute.")
				}
				folder = f
			} else if h := st.o.Host; h != nil {
				ch := make(chan string, 1)
				h.ChooseFolder("録音を書き出す先", func(f string) { ch <- f })
				folder = <-ch
			}
			if folder == "" {
				return nil, failure("The user cancelled the folder dialog. Nothing was exported.")
			}
			written, err := S.ExportRecordings(ids, folder)
			if err != nil {
				return nil, err
			}
			return jsonContent(map[string]any{"exported": written}), nil
		})
	case "export_video":
		path, err := a.str("path")
		if err != nil {
			return nil, err
		}
		if !filepath.IsAbs(path) {
			return nil, failure("path must be absolute.")
		}
		return st.onMain(ctx, func(finish func([]any, error)) {
			st.ExportTo(path, func(err error) {
				if err != nil {
					finish(nil, err)
					return
				}
				finish(text("Exported to "+path), nil)
			})
		})
	}
	return now(func() ([]any, error) { return st.editTool(name, a) })
}

func (a args) rawStrs(k string) ([]string, error) {
	raw, ok := a[k].([]any)
	if !ok || len(raw) == 0 {
		return nil, failure(fmt.Sprintf("%s must be a non-empty array of strings.", k))
	}
	var out []string
	for _, v := range raw {
		s, ok := v.(string)
		if !ok {
			return nil, failure(fmt.Sprintf("%s must be an array of strings.", k))
		}
		out = append(out, s)
	}
	return out, nil
}

func round3(v float64) float64 { return math.Round(v*1000) / 1000 }

// editTool はすぐ終わる道具（画面のスレッドで呼ぶ）。
func (st *Studio) editTool(name string, a args) ([]any, error) {
	S := st.St
	S.EndCoalescing()
	clipIDs := func() ([]string, error) {
		ids, err := a.strs("clip_ids")
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			if S.Clip(id) == nil {
				return nil, failure("No clip with ID " + id + ".")
			}
		}
		return ids, nil
	}
	switch name {
	case "add_media_clip":
		id, err := a.str("asset_id")
		if err != nil {
			return nil, err
		}
		start, err := a.num("start")
		if err != nil {
			return nil, err
		}
		asset := S.Project.Asset(strings.ToUpper(id))
		if asset == nil {
			return nil, failure("No asset with ID " + id + ".")
		}
		track := ""
		if a.has("track_id") {
			track = strings.ToUpper(a["track_id"].(string))
		} else {
			kind := model.TrackVideo
			if asset.Kind == model.AssetAudio {
				kind = model.TrackAudio
			}
			dur := 5.0
			if asset.Kind != model.AssetImage {
				dur = asset.Duration
			}
			track = freeTrack(&S.Project, kind, start, start+dur, false)
		}
		if track == "" {
			S.AddTrack(map[bool]model.TrackKind{true: model.TrackAudio, false: model.TrackVideo}[asset.Kind == model.AssetAudio])
			track = S.Project.Tracks[len(S.Project.Tracks)-1].ID
		}
		S.Message = ""
		cid := S.AddMediaClip(asset.ID, track, start)
		if cid == "" {
			return nil, failure("Could not place the clip: " + S.Message)
		}
		return jsonContent(map[string]any{"clip_id": cid, "track_id": track}), nil
	case "add_text_clip":
		start, err := a.num("start")
		if err != nil {
			return nil, err
		}
		dur := 3.0
		if a.has("duration") {
			if dur, err = a.num("duration"); err != nil {
				return nil, err
			}
		}
		if len(S.Project.TextTemplates) == 0 {
			return nil, failure("The project has no text templates.")
		}
		tid := S.Project.TextTemplates[0].ID
		if a.has("template_id") {
			tid = strings.ToUpper(a["template_id"].(string))
			if S.Project.Template(tid) == nil {
				return nil, failure("No text template with ID " + tid + ".")
			}
		}
		track := ""
		if a.has("track_id") {
			track = strings.ToUpper(a["track_id"].(string))
		} else {
			track = freeTrack(&S.Project, model.TrackVideo, start, start+dur, true)
		}
		if track == "" {
			S.AddTrack(model.TrackVideo)
			track = S.Project.Tracks[len(S.Project.Tracks)-1].ID
		}
		cid := S.AddTextClip(tid, track, start, dur)
		if cid == "" {
			return nil, failure("Could not place the text clip (is track_id a video track?).")
		}
		if props, ok := a["props"].(map[string]any); ok {
			if err := st.applyProps([]string{cid}, props); err != nil {
				return nil, err
			}
		}
		return jsonContent(map[string]any{"clip_id": cid, "track_id": track}), nil
	case "add_track":
		kind := model.TrackKind(fmt.Sprint(a["kind"]))
		if kind != model.TrackVideo && kind != model.TrackAudio {
			return nil, failure("kind must be video or audio.")
		}
		S.AddTrack(kind)
		t := S.Project.Tracks[len(S.Project.Tracks)-1]
		return jsonContent(map[string]any{"track_id": t.ID, "name": t.Name}), nil
	case "move_clip":
		id, err := a.str("clip_id")
		if err != nil {
			return nil, err
		}
		id = strings.ToUpper(id)
		start, err := a.num("start")
		if err != nil {
			return nil, err
		}
		c := S.Clip(id)
		if c == nil {
			return nil, failure("No clip with ID " + id + ".")
		}
		order := laneIDs(&S.Project)
		ti, _ := S.Locate(id)
		lane := 0
		if a.has("track_id") {
			from := slices.Index(order, S.Project.Tracks[ti].ID)
			to := slices.Index(order, strings.ToUpper(fmt.Sprint(a["track_id"])))
			if to < 0 {
				return nil, failure("No track with that ID.")
			}
			lane = to - from
		}
		S.MoveClips(map[string]bool{id: true}, start-c.Start, lane, order, "")
		c = S.Clip(id)
		ti, _ = S.Locate(id)
		if a.has("track_id") && S.Project.Tracks[ti].ID != strings.ToUpper(fmt.Sprint(a["track_id"])) {
			return nil, failure("The clip cannot go on that track (wrong kind or locked). It stays where it is in time order.")
		}
		return jsonContent(map[string]any{"clip_id": id, "start": c.Start, "track_id": S.Project.Tracks[ti].ID}), nil
	case "trim_clip":
		id, err := a.str("clip_id")
		if err != nil {
			return nil, err
		}
		id = strings.ToUpper(id)
		if S.Clip(id) == nil {
			return nil, failure("No clip with ID " + id + ".")
		}
		if a.has("start") {
			v, err := a.num("start")
			if err != nil {
				return nil, err
			}
			S.TrimLeft(id, v, "")
		}
		if a.has("end") {
			v, err := a.num("end")
			if err != nil {
				return nil, err
			}
			S.TrimRight(id, v, "")
		}
		c := S.Clip(id)
		return jsonContent(map[string]any{"clip_id": id, "start": c.Start, "end": c.End()}), nil
	case "split_clips":
		t, err := a.num("time")
		if err != nil {
			return nil, err
		}
		S.Selected = map[string]bool{}
		if a.has("clip_ids") {
			ids, err := clipIDs()
			if err != nil {
				return nil, err
			}
			for _, id := range ids {
				S.Selected[id] = true
			}
		}
		S.Playhead = t
		v := S.Version
		S.SplitAtPlayhead()
		if S.Version == v {
			return nil, failure("Nothing to split at that time.")
		}
		st.SetPlayhead(t)
		return jsonContent(map[string]any{"new_clip_ids": S.SelectedIDs()}), nil
	case "delete_clips":
		ids, err := clipIDs()
		if err != nil {
			return nil, err
		}
		S.Selected = map[string]bool{}
		for _, id := range ids {
			S.Selected[id] = true
		}
		if a.boolean("ripple") {
			S.RippleDeleteSelection()
		} else {
			S.DeleteSelection()
		}
		return text(fmt.Sprintf("Deleted %d clips.", len(ids))), nil
	case "set_clip_properties":
		ids, err := clipIDs()
		if err != nil {
			return nil, err
		}
		var fns []func(c *model.Clip)
		setNum := func(k string, fn func(c *model.Clip, v float64)) error {
			if !a.has(k) {
				return nil
			}
			v, err := a.num(k)
			if err != nil {
				return err
			}
			fns = append(fns, func(c *model.Clip) { fn(c, v) })
			return nil
		}
		for _, e := range []error{
			setNum("opacity", func(c *model.Clip, v float64) { c.Opacity = max(0, min(1, v)) }),
			setNum("volume", func(c *model.Clip, v float64) { c.Volume = max(0, v) }),
			setNum("fade_in", func(c *model.Clip, v float64) { c.Fade.In = max(0, v); c.Fade = c.Fade.Clamped(c.Duration) }),
			setNum("fade_out", func(c *model.Clip, v float64) { c.Fade.Out = max(0, v); c.Fade = c.Fade.Clamped(c.Duration) }),
			setNum("scale", func(c *model.Clip, v float64) { c.Transform.Scale = max(0.01, v) }),
			setNum("rotation", func(c *model.Clip, v float64) { c.Transform.Rotation = v * math.Pi / 180 }),
		} {
			if e != nil {
				return nil, e
			}
		}
		if name, ok := a["name"].(string); ok {
			fns = append(fns, func(c *model.Clip) { c.Name = name })
		}
		if pos, ok := a["position"].(map[string]any); ok {
			x, okx := pos["x"].(float64)
			y, oky := pos["y"].(float64)
			fns = append(fns, func(c *model.Clip) {
				if okx {
					c.Transform.Position.X = x
				}
				if oky {
					c.Transform.Position.Y = y
				}
			})
		}
		if len(fns) == 0 {
			return nil, failure("Give at least one property to change.")
		}
		S.Selected = map[string]bool{}
		for _, id := range ids {
			S.Selected[id] = true
		}
		S.UpdateSelected("", func(c *model.Clip) {
			for _, f := range fns {
				f(c)
			}
		})
		return text(fmt.Sprintf("Updated %d clips.", len(ids))), nil
	case "set_text_props":
		ids, err := clipIDs()
		if err != nil {
			return nil, err
		}
		props, ok := a["props"].(map[string]any)
		if !ok {
			return nil, failure("props must be an object.")
		}
		if err := st.applyProps(ids, props); err != nil {
			return nil, err
		}
		return text(fmt.Sprintf("Updated %d text clips.", len(ids))), nil
	case "set_output_range":
		if a.boolean("auto") {
			S.ResetOutputRange()
		} else {
			if a.has("start") {
				v, err := a.num("start")
				if err != nil {
					return nil, err
				}
				S.SetOutputStart(v, "")
			}
			if a.has("end") {
				v, err := a.num("end")
				if err != nil {
					return nil, err
				}
				S.SetOutputEnd(v, "")
			}
		}
		return jsonContent(map[string]any{"start": S.Project.OutputStart(), "end": S.Project.OutputEnd(), "auto": S.Project.OutputRange == nil}), nil
	case "set_canvas":
		c := S.Project.Canvas
		w, h, fps := c.Width, c.Height, c.FPS
		for k, p := range map[string]*int{"width": &w, "height": &h, "fps": &fps} {
			if a.has(k) {
				v, err := a.num(k)
				if err != nil || v < 1 || v > 8192 || v != math.Trunc(v) {
					return nil, failure(k + " must be a positive integer.")
				}
				*p = int(v)
			}
		}
		S.SetCanvas(w, h, fps)
		return jsonContent(map[string]any{"width": w, "height": h, "fps": fps}), nil
	case "seek":
		t, err := a.num("time")
		if err != nil {
			return nil, err
		}
		if p := st.prev.Peek(); p != nil {
			p.Pause()
		}
		st.SetPlayhead(t)
		return text(fmt.Sprintf("Playhead at %.3f s.", S.Playhead)), nil
	case "undo":
		if !S.CanUndo() {
			return nil, failure("Nothing to undo.")
		}
		S.Undo()
		return text("Undone."), nil
	case "redo":
		if !S.CanRedo() {
			return nil, failure("Nothing to redo.")
		}
		S.Redo()
		return text("Redone."), nil
	case "save_project":
		if S.Path == "" {
			return nil, failure("This project has never been saved. Save it from the app first (Cmd+S).")
		}
		if err := S.Save(); err != nil {
			return nil, err
		}
		return text("Saved " + S.Path), nil
	case "export_subtitles":
		path, err := a.str("path")
		if err != nil {
			return nil, err
		}
		if !filepath.IsAbs(path) {
			return nil, failure("path must be absolute.")
		}
		cues := editor.Cues(&S.Project)
		out := editor.SRT(cues)
		if f, _ := a["format"].(string); f == "vtt" {
			out = editor.VTT(cues)
		}
		if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
			return nil, err
		}
		return text(fmt.Sprintf("Wrote %d cues to %s", len(cues), path)), nil
	}
	return nil, failure("Unknown tool: " + name)
}

// applyProps はテキストクリップの props を書き換える（1 回の取り消しで戻る）。
func (st *Studio) applyProps(ids []string, props map[string]any) error {
	S := st.St
	type change struct {
		key   string
		value *model.PropValue
	}
	perClip := map[string][]change{}
	for _, id := range ids {
		c := S.Clip(id)
		if c.Content.Text == nil {
			return failure("Clip " + id + " is not a text clip.")
		}
		t := S.Project.Template(c.Content.Text.TemplateID)
		if t == nil {
			return failure("Clip " + id + " uses a missing template.")
		}
		for k, raw := range props {
			d := t.PropDef(k)
			if d == nil {
				var keys []string
				for _, p := range t.Props {
					keys = append(keys, p.Key)
				}
				return failure(fmt.Sprintf("Template %q has no prop %q. Its props: %s.", t.Name, k, strings.Join(keys, ", ")))
			}
			if raw == nil {
				perClip[id] = append(perClip[id], change{key: k})
				continue
			}
			v, err := propValue(d.Type, raw)
			if err != nil {
				return failure(fmt.Sprintf("%s: %v", k, err))
			}
			perClip[id] = append(perClip[id], change{k, &v})
		}
	}
	S.Edit(func(p *model.Project) {
		for id, cs := range perClip {
			ti, ci := S.Locate(id)
			c := &p.Tracks[ti].Clips[ci]
			c.Content = c.Content.Clone()
			if c.Content.Text.Props == nil {
				c.Content.Text.Props = map[string]model.PropValue{}
			}
			for _, ch := range cs {
				if ch.value == nil {
					delete(c.Content.Text.Props, ch.key)
				} else {
					c.Content.Text.Props[ch.key] = *ch.value
				}
			}
		}
	})
	return nil
}

func propValue(t model.PropType, raw any) (model.PropValue, error) {
	switch t {
	case model.PropString:
		if s, ok := raw.(string); ok {
			return model.StringValue(s), nil
		}
	case model.PropNumber:
		if f, ok := raw.(float64); ok {
			return model.NumberValue(f), nil
		}
	case model.PropBool:
		if b, ok := raw.(bool); ok {
			return model.BoolValue(b), nil
		}
	case model.PropColor:
		if s, ok := raw.(string); ok {
			c, err := model.ParseHex(s)
			if err != nil {
				return model.PropValue{}, err
			}
			return model.ColorValue(c), nil
		}
	case model.PropPoint:
		if m, ok := raw.(map[string]any); ok {
			x, _ := m["x"].(float64)
			y, _ := m["y"].(float64)
			return model.PointValue(model.Point{X: x, Y: y}), nil
		}
	}
	return model.PropValue{}, errors.New("expected a " + string(t))
}

// freeTrack はその時間が空いているトラック。front なら前面から、そうでなければ背面から探す。
func freeTrack(p *model.Project, kind model.TrackKind, from, to float64, front bool) string {
	idx := []int{}
	for i, t := range p.Tracks {
		if t.Kind == kind && !t.IsLocked {
			idx = append(idx, i)
		}
	}
	if front {
		slices.Reverse(idx)
	}
	for _, i := range idx {
		free := true
		for _, c := range p.Tracks[i].Clips {
			if c.Start < to-1e-9 && c.End() > from+1e-9 {
				free = false
				break
			}
		}
		if free {
			return p.Tracks[i].ID
		}
	}
	return ""
}

func assetList(as []model.Asset) []map[string]any {
	var out []map[string]any
	for _, a := range as {
		out = append(out, map[string]any{"id": a.ID, "name": a.DisplayName, "kind": a.Kind, "duration": a.Duration})
	}
	return out
}

func propJSON(v model.PropValue) any {
	switch v.Type {
	case model.PropString:
		return v.String
	case model.PropNumber:
		return v.Number
	case model.PropBool:
		return v.Bool
	case model.PropColor:
		return v.Color.Hex()
	case model.PropPoint:
		return map[string]any{"x": v.Point.X, "y": v.Point.Y}
	}
	return nil
}

// summary は get_project の中身（Swift 版と同じ形）。
func (st *Studio) summary() map[string]any {
	S := st.St
	p := &S.Project
	var file any
	if S.Path != "" {
		file = S.Path
	}
	out := map[string]any{
		"name": p.Name, "file": file, "has_unsaved_changes": S.Dirty,
		"canvas":            map[string]any{"width": p.Canvas.Width, "height": p.Canvas.Height, "fps": p.Canvas.FPS, "background": p.Canvas.BackgroundColor.Hex()},
		"output_range":      map[string]any{"start": p.OutputStart(), "end": p.OutputEnd(), "duration": p.Duration(), "auto": p.OutputRange == nil},
		"playhead":          S.Playhead,
		"selected_clip_ids": S.SelectedIDs(),
	}
	var assets []map[string]any
	for _, a := range p.Assets {
		assets = append(assets, map[string]any{"id": a.ID, "name": a.DisplayName, "kind": a.Kind, "duration": a.Duration, "path": a.Resolve(S.Base), "recording": S.IsRecording(a)})
	}
	out["assets"] = assets
	var templates []map[string]any
	for _, t := range p.TextTemplates {
		var props []map[string]any
		for _, d := range t.Props {
			props = append(props, map[string]any{"key": d.Key, "label": d.Label, "type": d.Type, "default": propJSON(d.DefaultValue)})
		}
		templates = append(templates, map[string]any{"id": t.ID, "name": t.Name, "props": props})
	}
	out["text_templates"] = templates
	var tracks []map[string]any
	for _, t := range p.Tracks {
		var clips []map[string]any
		for _, c := range t.Clips {
			m := map[string]any{"id": c.ID, "name": c.Name, "start": c.Start, "duration": c.Duration, "end": c.End()}
			switch {
			case c.Content.Media != nil:
				m["type"], m["asset_id"], m["source_start"] = "media", c.Content.Media.AssetID, c.Content.Media.SourceStart
			case c.Content.Text != nil:
				m["type"], m["template_id"] = "text", c.Content.Text.TemplateID
				if tm := p.Template(c.Content.Text.TemplateID); tm != nil {
					props := map[string]any{}
					for _, d := range tm.Props {
						if v, ok := c.Content.Text.Value(d.Key, *tm); ok {
							props[d.Key] = propJSON(v)
						}
					}
					m["props"] = props
				}
			}
			if c.Opacity != 1 {
				m["opacity"] = c.Opacity
			}
			if c.Volume != 1 {
				m["volume"] = c.Volume
			}
			if c.Fade.In > 0 {
				m["fade_in"] = c.Fade.In
			}
			if c.Fade.Out > 0 {
				m["fade_out"] = c.Fade.Out
			}
			if !c.Transform.IsIdentity() {
				m["position"] = map[string]any{"x": c.Transform.Position.X, "y": c.Transform.Position.Y}
				m["scale"] = c.Transform.Scale
				m["rotation"] = c.Transform.Rotation * 180 / math.Pi
			}
			clips = append(clips, m)
		}
		tracks = append(tracks, map[string]any{"id": t.ID, "name": t.Name, "kind": t.Kind, "muted": t.IsMuted, "hidden": t.IsHidden, "locked": t.IsLocked, "clips": clips})
	}
	out["tracks"] = tracks
	return out
}
