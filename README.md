# nanovid-go

[nanovid](../nanovid)（Swift / AVFoundation）を [MyGo](https://mygo.run/) で作り直したもの。
画面は MyGo のネイティブ UI（WebView なし）。レンダラ・編集アプリ・MCP・検査用 CLI がある。

- Go 1.27 以上、MyGo v1.0.0-beta.2
- 既存の `.nanovid`（Swift 版の `project.json`）をそのまま読み書きできる

## 構成

```
model/      編集内容（Project・Clip・Track・テンプレート）。Swift 版と同じ JSON。描画にも OS にも触らない
timeline/   プロジェクト → 「どのコマに何が見え、何が鳴るか」（Plan）。純粋な計算
render/     Plan → MyGo の render.Composition（絵と音）。書き出し・1 コマ描画・プレビューが同じ経路を通る
preview/    再生して見る部品（絵・音・再生の操作）
editor/     編集の操作（Store: 取り消し・選択・分割・移動・抜き取り・無音カット・字幕・コピーと貼り付け）。UI に触らない
studio/     編集アプリの画面（素材とテロップ・プレビュー・インスペクタ・タイムライン／字幕タブ・テンプレート編集）と MCP
cmd/nanovid-app  アプリ（プロジェクトごとに 1 ウィンドウ）
internal/exportjob  書き出しと 1 コマ描画を別プロセスで走らせる
internal/macav   録音（AVFoundation）と端末内の書き起こし（Speech）の native module。中身は swift/
internal/check   描いた絵の比較と、書き出しの往復検査（CLI と go test の両方から使う）
internal/sample  検査用のプロジェクトと素材を作る（素材は ffmpeg で作る）
cmd/nanovid      検査用 CLI
```

### レンダラの考え方

Swift 版は `AVMutableComposition` とカスタムコンポジタ（Core Image）で、プレビューと書き出しを
同じコンポジタに通していた。こちらは MyGo の `plugins/render` を土台にする。

- 1 コマは MyGo の ui のビューで、クリップ 1 本が 1 レイヤー（`render.Layer()`）。
  `Frame.Sequence` でクリップの区間だけ載せる。重なり順はトラックの順、同じトラックでは始まりの順
- 映像は `ui/video.Reader` で素材のコマを読み、`Bitmap.UpdateYUV` で貼る。
  読むのは描くとき（`Draw`）。ワーカーのゴルーチンで走るのでメインスレッドを塞がず、
  音を混ぜるためにコマを進めるだけのときは読まずに済む
- テキストはテンプレートを `ShapeRichTextWith` で組み、`Painter` で板と文字（縁取り・影）を描く。
  組み版はクリップごとに一度だけ。背景板が文字の実測範囲に追従する（`fitToNodeID`）のも Swift 版と同じ
- 配置（`MediaRect` / `OverlayRect`）は model に置き、描画と検査の説明（`Describe`）が同じ式を使う
- 音は素材の音を `Frame.Audio` で、クリップの区間・フェード込みの音量で鳴らす。
  映像トラックに置いたクリップの音も鳴らす（Swift 版と同じ）。
  `render.OpenSound` は素材を丸ごと展開するので使わず、素材のデコーダを鳴り始めまで飛ばし、
  鳴る長さで止めてから `render.NewSound` に渡す。展開するのはクリップが鳴る長さぶんだけ
- 描いた絵は GPU（Metal / Direct3D / Vulkan）で、符号化は OS のエンコーダ。CPU でも描ける

時刻はモデルでは秒（Swift 版と同じ）、計画からはコマ番号で扱う。編集でコマ境界に寄せてあるので丸めるだけでよい。

## アプリ

```sh
go run ./cmd/nanovid-app [プロジェクト.nanovid ...]   # 引数が無ければ新しいプロジェクト
go tool mygo build                                    # dist/darwin-arm64/Nanovid Go.app と dmg
```

配る .app は Developer ID で署名する（Hardened Runtime。マイクの entitlement は `entitlements.plist`）。
公証は Swift 版と同じ `nanovid` のプロファイル（`xcrun notarytool store-credentials nanovid`）で:

```sh
go tool mygo build -sign "Developer ID Application: <名前> (<チーム ID>)" -skip-notarize   # 署名だけ
go tool mygo build -sign "Developer ID Application: <名前> (<チーム ID>)"                  # 公証まで（mygo.json に macos.notarize が要る）
```

画面は Swift 版にならい、ふだんはプレビューとタイムラインだけにして編集対象に集中させる。
操作は触れるまで地も枠も描かず、あまり使わないものは「…」と右クリックに入れている。

- 上（タイトルバー）: 素材の欄の切り替え（⌘1）、プロジェクト名（押すとファイルのメニュー）、
  書き出し（⌘E）、インスペクタの切り替え（⌘2）
- 左（⌘1）: 素材（読み込み・ドロップ・「並べる」）とテロップのテンプレート（置く・編集・複製・消す）。
  タイムラインへドラッグして置ける
- 真ん中: プレビュー（灰色の地に置く）。右（⌘2）: 選んだクリップ（または プロジェクト）のインスペクタ
- 下の見出し: タイムライン／字幕の切り替え、再生、時刻、録音、分割、選んだときだけ複製と削除、
  「…」（無音を詰める・切り抜き・削除して詰める・トラックの追加）、拡大縮小（F で全体）
- 下: タイムライン（クリック・Shift・囲んで選ぶ、端で長さ、真ん中で移動とトラックの移動、⌘＋スクロールで拡大）と
  字幕タブ（テキストクリップを出る順に並べ、その場で打ち替える）。クリップは灰色の地に白い札で、種類は
  アイコンで見分ける。トラックの隠す・消音・固定は、オンのときかポインタが乗ったときだけ出す。
  上下の入れ替えと削除は見出しの右クリック
- テンプレートの編集はダイアログ。レイヤー（テキスト・図形）、配置、文字と図形の見た目、props（クリップごとに
  上書きできる項目）を編集し、保存で 1 回の取り消しにまとめる
- ファイル: 新規 ⌘N、開く ⌘O、保存 ⌘S、別名で保存 ⇧⌘S、書き出し ⌘E、素材を読み込む ⌘I、字幕を SRT / VTT で書き出す。
  閉じるときに未保存なら尋ねる。最近使った書類は OS の一覧に入る
- 無音カット（ゆるめ・ふつう・きつめ）と、Q / W で範囲を抜いて詰める抜き取り
- 録音（macOS）: タイムラインの見出しのマイクかファイルメニュー。プロジェクト（.nanovid パッケージ）の中の
  `Recordings/rec-日時.wav` に録り、止めると録り始めた再生ヘッドの所へ音声トラックに置く。まだ保存して
  いなければ先に保存先を選んでもらう。録音は素材の一覧の「書き出す…」で外へ写せる
- 字幕の自動生成（macOS 26 以降）: 字幕タブの「音声から字幕を作る」。言語（日本語・English）と
  テンプレートを選ぶと、書き出す範囲の音を端末内で書き起こし、新しいトラック「字幕（自動）」に並べる。
  言語モデルが無ければ、取り寄せてよいかを先に尋ねる

### macOS の部品（native module）と、ほかの OS

録音と書き起こしは MyGo の native module（`internal/macav`。Go のインターフェースを Swift で実装）。
`go tool mygo build` が Swift を組んで `.app` に入れ、マイクと音声認識の使用目的の説明を Info.plist に足す。
`go run` で試すときは先に `go tool mygo native build -target host ./internal/macav` を走らせる。

Swift の実装が無い OS（Linux・Windows）では作る関数が `errors.ErrUnsupported` を返し、アプリは録音と
自動生成の操作を出さないだけで、ほかは同じに動く。Linux 向けのビルドは Mac からも確かめられる:

```sh
GOOS=linux GOARCH=amd64 go build ./... && GOOS=linux GOARCH=amd64 go vet ./...
```

### キー

| キー | 操作 |
|---|---|
| Space / K / ⌘K | 再生・一時停止 |
| ← → / Shift+← → | 1 コマ / 10 コマ |
| J / L | 1 秒戻る / 進む |
| Home / End | 頭 / 終わり |
| S / ⌘B | 再生ヘッドで分割 |
| D | 複製 |
| Q / W | 抜く範囲の始め / 終わり（抜いて詰める） |
| Delete / ⌥⌘Delete | 削除 / 詰めて削除 |
| Esc / ⌘A / ⇧⌘A | 選択を外す / すべて選ぶ / 選択を外す |
| ⌘Z / ⇧⌘Z | 取り消す / やり直す（200 回まで。続けて動かす・打つのは 1 回にまとめる） |
| ⌘C / ⌘X / ⌘V | コピー / 切り取り / 貼り付け（素材とテンプレートごと。別のウィンドウへも） |
| = / - | タイムラインの拡大 / 縮小 |

### 書き出しは別プロセス

MyGo の ui のシグナルの仕組みはプロセスに 1 つで、画面のスレッドのもの。ウィンドウを開いたまま
別のゴルーチンで `render.Video` を回すと取り合いになって落ちる。そこで書き出しと 1 コマの描画（MCP の
`render_frame`）は、アプリ自身（または CLI）を最後の引数 `__export-worker` で起こし直して走らせる。
プロジェクトは標準入力に JSON で渡し、進み具合（`P 済んだコマ 全コマ`）・警告（`W`）・絵（`I base64`）を
標準出力で受け取る。中止すると書きかけのファイルは消す。

### MCP（AI から操作する）

ファイルのメニュー（タイトルバーのプロジェクト名）の「AI から操作させる（MCP）」で、Swift 版と同じ `http://127.0.0.1:47231/mcp`（Streamable HTTP）に立てる。
`NANOVID_MCP=1` で起動すると最初から立てる。操作するのはいちばん手前のウィンドウ。

```sh
claude mcp add --transport http nanovid http://127.0.0.1:47231/mcp
```

ツールは Swift 版と同じ名前・引数の 22 個（`get_project`・`import_media`・`add_clip`・`split`・`seek`・
`render_frame`・`cut_silence`・`export_video`・`export_recordings` など）。`export_audio` は無い。

## プレビューの作り

- 絵は書き出しと同じ Composition を `render.NewPlayer` で流す。CPU で描くので、幅 960 px に縮めて描く
  （`PreviewComposition`。置き場所は同じで、1 DIP あたりの px を変えるだけ。素材の映像も縮めて読む）。
  検査用プロジェクトで 1 コマ 18.7ms（M2 Pro、`go test ./preview -run x -bench PreviewFrame -benchtime 1x`）。
  原寸（1920）だと 42ms で 30fps に間に合わない
- 音は `render.Mixer`（audio.Decoder）がタイムラインの音を鳴らす端から混ぜ、`audio.Player` で鳴らす。
  素材は開いたまま少しずつ読むだけで、展開もキャッシュもしない。絵の位置と 120ms 以上ずれたら合わせ直す
- 右にいま映っているコマのレイヤー（前面が上、半透明なら不透明度）と、描かない・鳴らさないクリップ
- 編集すると 150ms 待ってから計画を作り直す（素材を開くのは別のゴルーチン、開いた素材は作り直しをまたいで使い回す）
- 止まっているときの絵は、そのコマを別のゴルーチンで `render.Still` で描いて重ねる。MyGo beta.2 では
  クリックなどの処理の中からプレイヤーをシークすると、何も載っていないコマ（黒）が映るため。
  `NANOVID_DEBUG_STILL=ディレクトリ` で描いた絵を PNG で書き出せる

## 確かめる

```sh
go build -o bin/nanovid ./cmd/nanovid

bin/nanovid sample /tmp/s/sample.nanovid          # 検査用プロジェクト（映像・画像・4 種のテンプレート・音・読めない素材）
bin/nanovid info   /tmp/s/sample.nanovid          # 計画を JSON で（レイヤー・音・区間・描かないクリップ）
bin/nanovid frames /tmp/s/sample.nanovid --out /tmp/s/frames                 # 区間ごとに 1 枚 PNG ＋ report.json
bin/nanovid frames /tmp/s/sample.nanovid --at 1.5,3 --renderer both          # GPU と CPU で描いて比べる
bin/nanovid export /tmp/s/sample.nanovid -o /tmp/s/out.mp4
bin/nanovid verify /tmp/s/sample.nanovid --out /tmp/s/verify                 # 書き出した動画を読み戻して 1 コマ描画と比べる

go test ./...          # 書き出しのメモリ上限の試験も含む（-short で飛ばす）
NANOVID_SHOT=/tmp/s/studio.png go test ./studio -run Screenshot   # 編集画面を PNG で撮る
```

### 方針を試験で守る

- 非破壊・中間ファイルなし: 素材は読むだけ。書き出し以外は何も書かない
- 省メモリ: `cmd/nanovid/memory_test.go` が、30 分の音の 6 秒だけを使う書き出しを別プロセスで走らせ、
  最大メモリが 320MB 以下かを見る（いまは約 135MB。素材を丸ごと展開すると約 990MB になり落ちる）

`frames` の report.json には、各コマに描いたレイヤー（不透明度・置き場所・映像なら素材の時刻）が入る。
`verify` は最初・区間ごとの真ん中・最後のコマを、書き出した動画から読み戻して比べる。
隣のコマとも比べるので、1 コマずれていれば落ちる。

終了コード: 0 = 問題なし、1 = 失敗、2 = 描けないクリップがある・比べて差が許容を超えた
（`sample` は読めない素材をわざと 1 本含むので、`frames` と `export` は 2 で終わる）。

## Swift 版との違い・まだのこと

移していないもの:

- MCP の `export_audio`、アプリ内の「最近使ったプロジェクト」画面（OS の最近使った書類には入る）

そのほか:

- 行送りは近似（CoreText の「書体の高さ＋lineSpacing」を、MyGo の「文字の大きさの倍数」1.2＋lineSpacing で置き換え）
- フォントの太さは NSFont.Weight（-1…1）を CSS の 100…900 に丸めている
- 音はクリップが鳴る長さぶんをメモリに展開する。素材全体よりはずっと小さいが、長いクリップ
  （1 時間の収録をそのまま置くなど）ではそのぶん要る（48kHz ステレオで 1 時間 約 1.4GB）。
  MyGo の書き出しが流し込みの音を受け取れるようになれば、そちらへ移す
- 止まっているときの絵は、目的のコマだけの 1 コマの Composition で描き、素材の映像は開いたままにする
  （mrender.Still はそのままだと前のコマをすべて組み立て、素材も頭から読む）。止まっている間の
  シーク（スクラブ）ではプレイヤーを動かさず、再生を始めるときに 1 度だけ合わせる。その MyGo の
  プレイヤーのシークは後ろのコマほど重い（試験の素材で 30〜100ms）
- プレビューの音と絵が合っているかは、耳では確かめていない（試験は混ぜた音の位置と音量まで）
- 録音と字幕の自動生成は、試験では偽の部品に差し替えて流れを確かめている。マイクの許可・実際の録音・
  言語モデルの取り寄せと書き起こしは、実機ではまだ見ていない（書き起こせる言語の一覧と、モデルの有無を
  尋ねるところまでは `mygo native call` で Swift を呼んで確かめた）
- 別名で保存すると、前のパッケージの中の録音は前の場所を指したまま（写さない）
- 止まっているときの絵の重ね描きは、実際のウィンドウではまだ見ていない（ウィンドウの無い ui.Tester では
  別のゴルーチンからシグナルの仕組みを使えないので、試験では切っている）

## アイコン

画面のアイコンは [Lucide](https://lucide.dev)（ISC ライセンス、`internal/icons/lucide/LICENSE`）。
使うものだけを `lucide-static` から `internal/icons/lucide/` に写して埋め込んでいる。
