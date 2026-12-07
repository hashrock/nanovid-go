package editor

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/hashrock/nanovid-go/model"
)

// RecordingsDir は .nanovid パッケージの中の、録音の置き場（Swift 版と同じ）。
const RecordingsDir = "Recordings"

// ErrNeedPackage は、録音の置き場が無い（まだ保存していないか、古い JSON 1 ファイルの形式）。
// 先に .nanovid パッケージとして保存してもらう。
var ErrNeedPackage = errors.New("録音はプロジェクトの中に保存されます。先にプロジェクトを保存してください")

// IsPackage は path が .nanovid パッケージ（ディレクトリ）か。
func IsPackage(path string) bool {
	if path == "" || filepath.Ext(path) == ".json" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// RecordingPath は新しい録音のファイル名（パッケージの Recordings/rec-日時.wav）。
// 置き場のフォルダも作る。決め打ちの場所（~/Movies など）には置かない。
func (s *Store) RecordingPath(now time.Time) (string, error) {
	if !IsPackage(s.Path) {
		return "", ErrNeedPackage
	}
	dir := filepath.Join(s.Path, RecordingsDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return FreeName("rec-"+now.Format("20060102-150405")+".wav", dir), nil
}

var recordingName = regexp.MustCompile(`^rec-\d{8}-\d{6}( \d+)?\.wav$`)

// IsRecording はこのアプリで録音した音か。目印は持たないので、置き場所と名前で見分ける
// （パッケージの Recordings/ の中か、rec-20261110-153000.wav の形の名前）。
func (s *Store) IsRecording(a model.Asset) bool {
	if a.Kind != model.AssetAudio {
		return false
	}
	if IsPackage(s.Path) {
		dir := filepath.Join(s.Path, RecordingsDir) + string(filepath.Separator)
		if strings.HasPrefix(a.Resolve(s.Base), dir) {
			return true
		}
	}
	return recordingName.MatchString(filepath.Base(a.Path))
}

// Recordings はこのプロジェクトの録音（素材の並び順）。ids が空ならすべて。
func (s *Store) Recordings(ids []string) []model.Asset {
	var out []model.Asset
	for _, a := range s.Project.Assets {
		if (len(ids) == 0 || slices.Contains(ids, a.ID)) && s.IsRecording(a) {
			out = append(out, a)
		}
	}
	return out
}

// ExportRecordings は録音を folder へ写す。名前はもとのまま、同じ名前があれば番号を付ける
// （黙って上書きしない）。先に全部あるかを見るので、途中まで写して止まることはない。
func (s *Store) ExportRecordings(ids []string, folder string) ([]string, error) {
	recs := s.Recordings(ids)
	if len(recs) == 0 {
		return nil, errors.New("書き出す録音がありません")
	}
	for _, a := range recs {
		if _, err := os.Stat(a.Resolve(s.Base)); err != nil {
			return nil, fmt.Errorf("録音のファイルが見つかりません: %s", filepath.Base(a.Path))
		}
	}
	var written []string
	for _, a := range recs {
		src := a.Resolve(s.Base)
		dst := FreeName(filepath.Base(src), folder)
		if err := copyFile(src, dst); err != nil {
			return written, err
		}
		written = append(written, dst)
	}
	return written, nil
}

// FreeName は folder の中で空いている名前。name.wav → name 2.wav → name 3.wav …
func FreeName(name, folder string) string {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	p := filepath.Join(folder, name)
	for i := 2; ; i++ {
		if _, err := os.Lstat(p); errors.Is(err, os.ErrNotExist) {
			return p
		}
		p = filepath.Join(folder, fmt.Sprintf("%s %d%s", base, i, ext))
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	return out.Close()
}

// PlaceRecording は録り終えた音を素材に足し、録り始めた時刻 at に音声トラックへ置く
// （最後の音声トラック。無ければ作る）。置いたクリップの ID を返す。
func (s *Store) PlaceRecording(a model.Asset, at float64) string {
	added := s.AddAssets([]model.Asset{a})
	if len(added) == 0 {
		return ""
	}
	track := ""
	for i := len(s.Project.Tracks) - 1; i >= 0; i-- {
		if s.Project.Tracks[i].Kind == model.TrackAudio {
			track = s.Project.Tracks[i].ID
			break
		}
	}
	if track == "" {
		s.AddTrack(model.TrackAudio)
		track = s.Project.Tracks[len(s.Project.Tracks)-1].ID
	}
	return s.AddMediaClip(added[0].ID, track, at)
}
