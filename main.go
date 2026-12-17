package main

import (
	_ "embed"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"path/filepath"
	"strings"
	"runtime/debug"
	"syscall"
	"time"
	"unsafe"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

//go:embed icon.ico
var embeddedIcon []byte

const pkgFamily = "Facebook.Muse_8xx8rvfyw5nnt"

var (
	localAppData = os.Getenv("LOCALAPPDATA")
	localState   = filepath.Join(localAppData, "Packages", pkgFamily, "LocalState")
	baseDir      = filepath.Join(localAppData, "MuseOfficialSwitcher")
	profilesDir  = filepath.Join(baseDir, "profiles")
	stateFile    = filepath.Join(baseDir, "state.json")
	logFile      = filepath.Join(baseDir, "switcher.log")
	logBox       *walk.TextEdit
	mainWin      *walk.MainWindow
	cardsWidget  *walk.CustomWidget
	cards        []cardInfo
	hoverIndex   = -1
	buttonsWidget *walk.CustomWidget
	hoverButton  = -1
)

type State struct {
	Current  string   `json:"current"`
	Accounts []string `json:"accounts"`
	Lang     string   `json:"lang,omitempty"`
}

func logMsg(msg string) {
	line := fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), msg)
	os.MkdirAll(baseDir, 0755)
	if f, err := os.OpenFile(logFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644); err == nil {
		f.WriteString(line + "\r\n")
		f.Close()
	}
	if logBox != nil {
		logBox.AppendText(line + "\r\n")
	}
}

func loadState() State {
	data, err := os.ReadFile(stateFile)
	if err == nil {
		var s State
		if json.Unmarshal(data, &s) == nil && len(s.Accounts) > 0 {
			return s
		}
	}
	return State{Current: "账号 1", Accounts: []string{"账号 1"}}
}

func saveState(s State) {
	os.MkdirAll(baseDir, 0755)
	data, _ := json.MarshalIndent(s, "", "  ")
	os.WriteFile(stateFile, data, 0644)
}

func snapshotPath(account string) string {
	return filepath.Join(profilesDir, account, "LocalState")
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func validName(name string) bool {
	return strings.TrimSpace(name) != "" && !strings.ContainsAny(name, `\/:*?"<>|`)
}

func officialRunning() bool {
	out, _ := exec.Command("tasklist", "/FI", "IMAGENAME eq Muse.Root.exe", "/NH").Output()
	return strings.Contains(string(out), "Muse.Root.exe")
}

func stopOfficial() bool {
	if !officialRunning() {
		logMsg("官方版未在运行")
		return true
	}
	logMsg("强制结束官方版进程...")
	exec.Command("taskkill", "/F", "/IM", "Muse.Root.exe").Run()
	exec.Command("taskkill", "/F", "/IM", "Muse.ChromeHost.exe").Run()
	// 只结束命令行含 Facebook.Muse 的 WebView2 子进程
	ps := "Get-CimInstance Win32_Process -Filter \"Name='msedgewebview2.exe'\" | Where-Object { $_.CommandLine -like '*Facebook.Muse*' } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }"
	exec.Command("powershell", "-NoProfile", "-Command", ps).Run()
	for i := 0; i < 10; i++ {
		time.Sleep(500 * time.Millisecond)
		if !officialRunning() {
			logMsg("官方版已完全结束")
			return true
		}
	}
	logMsg("错误：官方版进程仍在运行，无法换账号")
	return false
}

func startOfficial() {
	logMsg("启动官方版...")
	exec.Command("explorer.exe", `shell:AppsFolder\`+pkgFamily+"!App").Start()
}

func moveSafe(src, dst string) error {
	if exists(dst) {
		return fmt.Errorf("目标已存在，为安全起见不覆盖：%s", dst)
	}
	os.MkdirAll(filepath.Dir(dst), 0755)
	if err := os.Rename(src, dst); err != nil {
		return err
	}
	logMsg(fmt.Sprintf("已搬移：%s -> %s", src, dst))
	return nil
}

func switchAccount(target string) {
	state := loadState()
	if target == state.Current {
		logMsg(fmt.Sprintf("目前已经是「%s」，直接开启官方版", target))
		startOfficial()
		return
	}
	curSnap := snapshotPath(state.Current)
	tgtSnap := snapshotPath(target)
	if exists(localState) && exists(curSnap) {
		walk.MsgBox(mainWin, "中止切换", fmt.Sprintf("「%s」的快照文件夹已存在，状态不一致，为安全起见中止。\n请看 log，不要手动删文件夹。", state.Current), walk.MsgBoxOK|walk.MsgBoxIconError)
		logMsg("中止：目前账号快照已存在，状态不一致")
		return
	}
	r := walk.MsgBox(mainWin, "Muse 账号切换器", fmt.Sprintf("切换到「%s」？\n官方版会先完全关闭（未发送的输入可能丢失），换好数据后自动重开。", target), walk.MsgBoxYesNo|walk.MsgBoxIconQuestion)
	if r != walk.DlgCmdYes {
		return
	}
	if !stopOfficial() {
		return
	}
	time.Sleep(800 * time.Millisecond)
	moved := false
	var err error
	if exists(localState) {
		err = moveSafe(localState, curSnap)
		moved = err == nil
	} else {
		logMsg("目前没有 LocalState（官方版可能从未登录），跳过保存")
	}
	if err == nil {
		if exists(tgtSnap) {
			err = moveSafe(tgtSnap, localState)
			if err == nil {
				logMsg(fmt.Sprintf("已载入「%s」的登录数据", target))
			}
		} else {
			logMsg(fmt.Sprintf("「%s」还没有快照，官方版将以全新状态开启，请在官方版登录该账号", target))
		}
	}
	if err != nil {
		logMsg("错误：" + err.Error())
		if moved && !exists(localState) && exists(curSnap) {
			if os.Rename(curSnap, localState) == nil {
				logMsg("已回滚，目前账号数据已还原")
			} else {
				logMsg("回滚失败，数据在 " + curSnap)
			}
		}
		walk.MsgBox(mainWin, "切换失败", "切换失败，已尝试还原。\n详细请看下方 log。", walk.MsgBoxOK|walk.MsgBoxIconError)
		return
	}
	state.Current = target
	saveState(state)
	logMsg("切换完成，目前账号：" + target)
	rebuildTrayMenu()
	refreshButtons()
	startOfficial()
}

func backupCurrent() {
	state := loadState()
	r := walk.MsgBox(mainWin, "备份", fmt.Sprintf("备份「%s」目前的官方版数据？\n会先完全关闭官方版，备份完自动重开。", state.Current), walk.MsgBoxYesNo|walk.MsgBoxIconQuestion)
	if r != walk.DlgCmdYes {
		return
	}
	if !exists(localState) {
		walk.MsgBox(mainWin, "备份", "找不到官方版数据文件夹，无法备份。", walk.MsgBoxOK|walk.MsgBoxIconWarning)
		return
	}
	if !stopOfficial() {
		return
	}
	time.Sleep(800 * time.Millisecond)
	dst := filepath.Join(baseDir, "backups", time.Now().Format("20060102-150405")+"-"+state.Current, "LocalState")
	os.MkdirAll(dst, 0755)
	logMsg("备份中 -> " + dst)
	cmd := exec.Command("robocopy", localState, dst, "/E", "/NFL", "/NDL", "/NJH", "/NJS", "/R:2", "/W:1")
	cmd.Run()
	if cmd.ProcessState.ExitCode() < 8 {
		logMsg("备份完成")
		walk.MsgBox(mainWin, "备份", "备份完成：\n"+dst, walk.MsgBoxOK|walk.MsgBoxIconInformation)
	} else {
		logMsg(fmt.Sprintf("备份可能不完整，robocopy 退出码 %d", cmd.ProcessState.ExitCode()))
		walk.MsgBox(mainWin, "备份", "备份可能不完整，请看 log。", walk.MsgBoxOK|walk.MsgBoxIconWarning)
	}
	startOfficial()
}

func inputDialog(title, prompt, def string) (string, bool) {
	var dlg *walk.Dialog
	var edit *walk.LineEdit
	var okBtn, cancelBtn *walk.PushButton
	result := ""
	accepted := false
	Dialog{
		AssignTo:      &dlg,
		Title:         title,
		DefaultButton: &okBtn,
		CancelButton:  &cancelBtn,
		MinSize:       Size{Width: 360, Height: 130},
		Layout:        VBox{},
		Children: []Widget{
			Label{Text: prompt},
			LineEdit{AssignTo: &edit, Text: def},
			Composite{
				Layout: HBox{},
				Children: []Widget{
					HSpacer{},
					PushButton{AssignTo: &okBtn, Text: "确定", OnClicked: func() {
						result = edit.Text()
						accepted = true
						dlg.Accept()
					}},
					PushButton{AssignTo: &cancelBtn, Text: "取消", OnClicked: func() { dlg.Cancel() }},
				},
			},
		},
	}.Run(mainWin)
	return strings.TrimSpace(result), accepted
}


// ---- 账号身份识别：虚拟形象名称优先，其次邮箱/ID尾号；不碰 token 文件 ----
var emailRe = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
var genericNameRe = regexp.MustCompile(`"name"\s*:\s*"([^"\\]{1,30})"`)
var nameKeyRe = regexp.MustCompile(`(?i)"(assistant[_-]?name|avatar[_-]?name|muse[_-]?name|persona[_-]?name|display[_-]?name|nickname|agent[_-]?name|bot[_-]?name)"\s*:\s*"([^"\\]{1,30})"`)

func accountIdentity(dir string) (string, string) {
	if !exists(dir) {
		return "", ""
	}
	var email, name, idTail string
	filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			base := strings.ToLower(info.Name())
			if base == "cache" || base == "code cache" || base == "gpucache" || base == "shadercache" || base == "blob_storage" {
				return filepath.SkipDir
			}
			return nil
		}
		lower := strings.ToLower(info.Name())
		if strings.Contains(lower, "token") || strings.Contains(lower, "credential") || strings.Contains(lower, "secret") || strings.Contains(lower, "cookies") {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(lower))
		if ext != ".json" && ext != ".log" && ext != ".ldb" && ext != ".txt" && lower != "current" {
			return nil
		}
		if info.Size() > 8*1024*1024 {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		text := string(data)
		if name == "" {
			if m := nameKeyRe.FindStringSubmatch(text); m != nil {
				name = strings.TrimSpace(m[2])
			}
		}
		if name == "" {
			// 通用 "name":"X" 且附近 300 字符内有 avatar/assistant/persona/identity
			for _, m := range genericNameRe.FindAllStringSubmatchIndex(text, -1) {
				lo := m[0] - 300
				if lo < 0 {
					lo = 0
				}
				ctx := strings.ToLower(text[lo:m[0]])
				if strings.Contains(ctx, "avatar") || strings.Contains(ctx, "assistant") || strings.Contains(ctx, "persona") || strings.Contains(ctx, "identity") {
					name = strings.TrimSpace(text[m[2]:m[3]])
					break
				}
			}
		}
		if email == "" && ext == ".json" {
			if m := emailRe.FindString(text); m != "" && !strings.Contains(m, "example") {
				email = m
			}
		}
		if idTail == "" && lower == "defaults.json" {
			var obj map[string]interface{}
			if json.Unmarshal(data, &obj) == nil {
				if v, ok := obj["muse_sign_in_user"].(string); ok && len(v) >= 4 {
					idTail = v[len(v)-4:]
				}
			}
		}
		return nil
	})
	extra := email
	if extra == "" && idTail != "" {
		extra = "ID:…" + idTail
	}
	return name, extra
}


type cardInfo struct {
	account string
	title   string
	extra   string
	current bool
	avatar  string
}

const cardH = 76
const cardGap = 12

func paintCards(canvas *walk.Canvas, bounds walk.Rectangle) error {
	w := bounds.Width
	if cardsWidget != nil {
		w = cardsWidget.Width()
	}
	h := bounds.Height
	// 背景：多色柔光渐变（玻璃需要有东西可透）
	canvas.GradientFillRectangle(walk.RGB(219, 234, 254), walk.RGB(237, 233, 254), walk.Vertical, walk.Rectangle{X: 0, Y: 0, Width: w, Height: h})
	blob1, _ := walk.NewSolidColorBrush(walk.RGB(191, 219, 254))
	canvas.FillEllipse(blob1, walk.Rectangle{X: -60, Y: -70, Width: 240, Height: 180})
	blob1.Dispose()
	blob2, _ := walk.NewSolidColorBrush(walk.RGB(221, 214, 254))
	canvas.FillEllipse(blob2, walk.Rectangle{X: w - 170, Y: h - 110, Width: 230, Height: 170})
	blob2.Dispose()
	titleFont, _ := walk.NewFont("Microsoft YaHei", 15, 0)
	extraFont, _ := walk.NewFont("Microsoft YaHei", 10, 0)
	badgeFont, _ := walk.NewFont("Microsoft YaHei", 10, 0)
	defer titleFont.Dispose()
	defer extraFont.Dispose()
	defer badgeFont.Dispose()
	for i, c := range cards {
		y := 8 + i*(cardH+cardGap)
		rect := walk.Rectangle{X: 8, Y: y, Width: w - 16, Height: cardH}
		// 柔阴影（不压暗）
		shadowBrush, _ := walk.NewSolidColorBrush(walk.RGB(203, 213, 235))
		canvas.FillRoundedRectangle(shadowBrush, walk.Rectangle{X: rect.X, Y: rect.Y + 5, Width: rect.Width, Height: rect.Height}, walk.Size{Width: 40, Height: 40})
		shadowBrush.Dispose()
		// 玻璃卡面：白色高透明模拟色，选中态 accent 浅蓝填充（规范：选中 opacity 0.15）
		face := walk.RGB(252, 253, 255)
		if c.current {
			face = walk.RGB(219, 234, 254)
		} else if i == hoverIndex {
			face = walk.RGB(255, 255, 255)
		}
		brush, _ := walk.NewSolidColorBrush(face)
		canvas.FillRoundedRectangle(brush, rect, walk.Size{Width: 40, Height: 40})
		brush.Dispose()
		// 1px 折射边：顶边高光 + 整体描边
		borderColor := walk.RGB(226, 232, 240)
		if c.current {
			borderColor = walk.RGB(59, 130, 246)
		}
		if c.current {
			bb, _ := walk.NewSolidColorBrush(borderColor)
			bp, _ := walk.NewGeometricPen(walk.PenSolid, 2, bb)
			canvas.DrawRoundedRectangle(bp, rect, walk.Size{Width: 40, Height: 40})
			bp.Dispose()
			bb.Dispose()
		} else {
			pen, _ := walk.NewCosmeticPen(walk.PenSolid, borderColor)
			canvas.DrawRoundedRectangle(pen, rect, walk.Size{Width: 40, Height: 40})
			pen.Dispose()
		}
		hlPen, _ := walk.NewCosmeticPen(walk.PenSolid, walk.RGB(255, 255, 255))
		canvas.DrawLine(hlPen, walk.Point{X: rect.X + 24, Y: rect.Y + 2}, walk.Point{X: rect.X + rect.Width - 24, Y: rect.Y + 2})
		hlPen.Dispose()
		// 左侧虚拟形象头像：能获取到图片才显示，获取不到不占位
		textX := rect.X + 24
		if c.avatar != "" {
			if bmp, err := walk.NewBitmapFromFile(c.avatar); err == nil {
				canvas.DrawImageStretched(bmp, walk.Rectangle{X: rect.X + 16, Y: rect.Y + 14, Width: 48, Height: 48})
				bmp.Dispose()
				textX = rect.X + 80
			}
		}
		// 文字层级
		titleRight := 24
		if c.current {
			titleRight = 110
		}
		canvas.DrawText(c.title, titleFont, walk.RGB(15, 23, 42), walk.Rectangle{X: textX, Y: rect.Y + 12, Width: rect.X + rect.Width - textX - titleRight, Height: 28}, walk.TextLeft|walk.TextVCenter|walk.TextSingleLine|walk.TextEndEllipsis)
		if c.extra != "" {
			canvas.DrawText(c.extra, extraFont, walk.RGB(100, 116, 139), walk.Rectangle{X: textX, Y: rect.Y + 42, Width: rect.X + rect.Width - textX - titleRight, Height: 20}, walk.TextLeft|walk.TextVCenter|walk.TextSingleLine|walk.TextEndEllipsis)
		}
		// 选中徽标：蓝色药丸「✓ 当前」
		if c.current {
			pill := walk.Rectangle{X: rect.X + rect.Width - 92, Y: rect.Y + 22, Width: 76, Height: 28}
			pb, _ := walk.NewSolidColorBrush(walk.RGB(37, 99, 235))
			canvas.FillRoundedRectangle(pb, pill, walk.Size{Width: 28, Height: 28})
			pb.Dispose()
			canvas.DrawText("✓ 当前", badgeFont, walk.RGB(255, 255, 255), pill, walk.TextCenter|walk.TextVCenter|walk.TextSingleLine)
		}
	}
	return nil
}

func cardIndexAt(y int) int {
	for i := range cards {
		top := 8 + i*(cardH+cardGap)
		if y >= top && y < top+cardH {
			return i
		}
	}
	return -1
}


func findAvatarImage(dir string) string {
	best := ""
	var bestTime time.Time
	filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(info.Name()))
		if ext != ".png" && ext != ".jpg" && ext != ".jpeg" && ext != ".webp" {
			return nil
		}
		if info.Size() < 3*1024 || info.Size() > 2*1024*1024 {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		cfg, _, err := image.DecodeConfig(f)
		f.Close()
		if err != nil {
			return nil
		}
		// 头像通常为正方形
		if cfg.Width < 64 || cfg.Width > 1024 || cfg.Width != cfg.Height {
			return nil
		}
		if info.ModTime().After(bestTime) {
			bestTime = info.ModTime()
			best = path
		}
		return nil
	})
	return best
}

func refreshButtons() {
	state := loadState()
	cards = nil
	for _, account := range state.Accounts {
		acc := account
		title := acc
		dir := snapshotPath(acc)
		if acc == state.Current {
			dir = localState
		} else if !exists(snapshotPath(acc)) {
			title = acc + "（尚未登录，点了去登录）"
		}
		extra := ""
		if avatarName, ex := accountIdentity(dir); avatarName != "" || ex != "" {
			if avatarName != "" {
				title = avatarName + "（" + acc + "）"
			}
			extra = ex
		}
		cards = append(cards, cardInfo{account: acc, title: title, extra: extra, current: acc == state.Current, avatar: findAvatarImage(dir)})
	}
	if cardsWidget != nil {
		h := 12 + len(cards)*(cardH+cardGap)
		cardsWidget.SetMinMaxSize(walk.Size{Width: 400, Height: h}, walk.Size{Width: 0, Height: h})
		cardsWidget.Invalidate()
		if mainWin != nil {
			mainWin.RequestLayout()
		}
	}
}


func identityDiagnostic() {
	state := loadState()
	var sb strings.Builder
	dirs := map[string]string{state.Current + "（当前）": localState}
	for _, a := range state.Accounts {
		if a != state.Current {
			dirs[a] = snapshotPath(a)
		}
	}
	keyRe := regexp.MustCompile(`(?i)"([a-z0-9_\\-]*(name|avatar|persona|identity|email|user)[a-z0-9_\\-]*)"\\s*:\\s*"([^"\\]{0,40})"`)
	for label, dir := range dirs {
		sb.WriteString("== " + label + " ==\n" + dir + "\n")
		filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return nil
			}
			lower := strings.ToLower(info.Name())
			if strings.Contains(lower, "token") || strings.Contains(lower, "credential") || strings.Contains(lower, "secret") || strings.Contains(lower, "cookies") {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(lower))
			if (ext != ".json" && ext != ".log" && ext != ".ldb" && ext != ".txt") || info.Size() > 8*1024*1024 {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return nil
			}
			seen := map[string]bool{}
			for _, m := range keyRe.FindAllStringSubmatch(string(data), -1) {
				line := m[1] + " = " + m[3]
				if !seen[line] {
					seen[line] = true
					rel, _ := filepath.Rel(dir, path)
					sb.WriteString(rel + " :: " + line + "\n")
				}
			}
			return nil
		})
	}
	exe, _ := os.Executable()
	out := filepath.Join(filepath.Dir(exe), "identity-scan.txt")
	os.WriteFile(out, []byte(sb.String()), 0644)
	logMsg("识别诊断已写入 " + out)
	walk.MsgBox(mainWin, "识别诊断", "已写入同目录 identity-scan.txt\n把文件内容发给 NOMI 即可定位虚拟形象名称字段。", walk.MsgBoxOK|walk.MsgBoxIconInformation)
}


var pillButtons = []string{"＋ 新增账号", "改名当前账号", "备份当前账号", "开启官方版", "识别诊断"}

func pillRect(i, w int) walk.Rectangle {
	col := i % 3
	row := i / 3
	bw := (w - 16 - 24) / 3
	return walk.Rectangle{X: 8 + col*(bw+12), Y: 6 + row*52, Width: bw, Height: 42}
}

func buttonIndexAt(x, y int) int {
	w := 520
	if buttonsWidget != nil {
		w = buttonsWidget.Width()
	}
	for i := range pillButtons {
		r := pillRect(i, w)
		if x >= r.X && x < r.X+r.Width && y >= r.Y && y < r.Y+r.Height {
			return i
		}
	}
	return -1
}

func paintButtons(canvas *walk.Canvas, bounds walk.Rectangle) error {
	w := bounds.Width
	if buttonsWidget != nil {
		w = buttonsWidget.Width()
	}
	canvas.GradientFillRectangle(walk.RGB(237, 233, 254), walk.RGB(219, 234, 254), walk.Vertical, walk.Rectangle{X: 0, Y: 0, Width: w, Height: bounds.Height})
	font, _ := walk.NewFont("Microsoft YaHei", 11, 0)
	defer font.Dispose()
	for i, text := range pillButtons {
		r := pillRect(i, w)
		shadow, _ := walk.NewSolidColorBrush(walk.RGB(203, 213, 235))
		canvas.FillRoundedRectangle(shadow, walk.Rectangle{X: r.X, Y: r.Y + 3, Width: r.Width, Height: r.Height}, walk.Size{Width: 42, Height: 42})
		shadow.Dispose()
		face := walk.RGB(252, 253, 255)
		if i == hoverButton {
			face = walk.RGB(219, 234, 254)
		}
		brush, _ := walk.NewSolidColorBrush(face)
		canvas.FillRoundedRectangle(brush, r, walk.Size{Width: 42, Height: 42})
		brush.Dispose()
		pen, _ := walk.NewCosmeticPen(walk.PenSolid, walk.RGB(203, 213, 225))
		canvas.DrawRoundedRectangle(pen, r, walk.Size{Width: 42, Height: 42})
		pen.Dispose()
		canvas.DrawText(text, font, walk.RGB(30, 41, 59), r, walk.TextCenter|walk.TextVCenter|walk.TextSingleLine)
	}
	return nil
}

func addAccount() {
	name, ok := inputDialog("新增账号", "新账号名称（例如：Work）：", "")
	if !ok || name == "" {
		return
	}
	if !validName(name) {
		walk.MsgBox(mainWin, "新增账号", `名称不能包含 \ / : * ? " < > |`, walk.MsgBoxOK|walk.MsgBoxIconWarning)
		return
	}
	state := loadState()
	for _, a := range state.Accounts {
		if a == name {
			walk.MsgBox(mainWin, "新增账号", fmt.Sprintf("「%s」已经在列表里了。", name), walk.MsgBoxOK|walk.MsgBoxIconInformation)
			return
		}
	}
	state.Accounts = append(state.Accounts, name)
	saveState(state)
	logMsg(fmt.Sprintf("已新增账号「%s」，点它的卡片就会切过去登录", name))
	refreshButtons()
}

func renameCurrent() {
	state := loadState()
	name, ok := inputDialog("改名", fmt.Sprintf("当前账号「%s」改名为：", state.Current), state.Current)
	if !ok || name == "" || name == state.Current {
		return
	}
	dup := false
	for _, a := range state.Accounts {
		if a == name {
			dup = true
		}
	}
	if !validName(name) || dup {
		walk.MsgBox(mainWin, "改名", "名称不合法或已存在。", walk.MsgBoxOK|walk.MsgBoxIconWarning)
		return
	}
	oldDir := filepath.Join(profilesDir, state.Current)
	if exists(oldDir) {
		os.Rename(oldDir, filepath.Join(profilesDir, name))
	}
	for i, a := range state.Accounts {
		if a == state.Current {
			state.Accounts[i] = name
		}
	}
	state.Current = name
	saveState(state)
	logMsg(fmt.Sprintf("当前账号已改名为「%s」", name))
	refreshButtons()
}


var trayIcon *walk.NotifyIcon
var quitting bool

func setupTray(mw *walk.MainWindow) {
	ni, err := walk.NewNotifyIcon(mw)
	if err != nil {
		return
	}
	trayIcon = ni
	os.MkdirAll(baseDir, 0755)
	iconPath := filepath.Join(baseDir, "switcher.ico")
	os.WriteFile(iconPath, embeddedIcon, 0644)
	if ico, err := walk.NewIconFromFile(iconPath); err == nil {
		ni.SetIcon(ico)
	} else if ico, err := walk.NewIconFromResourceId(1); err == nil {
		ni.SetIcon(ico)
	}
	ni.SetToolTip("Muse 账号切换器")
	ni.SetVisible(true)
	ni.MouseUp().Attach(func(x, y int, button walk.MouseButton) {
		if button == walk.LeftButton {
			mw.Show()
			mw.Activate()
		}
	})
	rebuildTrayMenu()
	// 关闭/最小化缩到托盘
	mw.SizeChanged().Attach(func() {
		user32 := syscall.NewLazyDLL("user32.dll")
		isIconic := user32.NewProc("IsIconic")
		if r, _, _ := isIconic.Call(uintptr(mw.Handle())); r != 0 {
			mw.Hide()
		}
	})
	mw.Closing().Attach(func(canceled *bool, reason walk.CloseReason) {
		if !quitting {
			*canceled = true
			mw.Hide()
		}
	})
}

func rebuildTrayMenu() {
	if trayIcon == nil {
		return
	}
	menu := trayIcon.ContextMenu()
	actions := menu.Actions()
	for actions.Len() > 0 {
		actions.RemoveAt(0)
	}
	state := loadState()
	for _, account := range state.Accounts {
		acc := account
		a := walk.NewAction()
		label := acc
		if acc == state.Current {
			label = "✓ " + acc + "（当前）"
		}
		a.SetText(label)
		a.Triggered().Attach(func() { switchAccount(acc); rebuildTrayMenu() })
		actions.Add(a)
	}
	actions.Add(walk.NewSeparatorAction())
	open := walk.NewAction()
	open.SetText("开启官方版")
	open.Triggered().Attach(func() { startOfficial() })
	actions.Add(open)
	show := walk.NewAction()
	show.SetText("显示主窗口")
	show.Triggered().Attach(func() {
		if mainWin != nil {
			mainWin.Show()
			mainWin.Activate()
		}
	})
	actions.Add(show)
	quit := walk.NewAction()
	quit.SetText("退出")
	quit.Triggered().Attach(func() {
		quitting = true
		if trayIcon != nil {
			trayIcon.SetVisible(false)
			trayIcon.Dispose()
		}
		if mainWin != nil {
			mainWin.Close()
		}
	})
	actions.Add(quit)
}

func crashBox(msg string) {
	user32 := syscall.NewLazyDLL("user32.dll")
	proc := user32.NewProc("MessageBoxW")
	t, _ := syscall.UTF16PtrFromString("Muse 账号切换器出错")
	m, _ := syscall.UTF16PtrFromString(msg)
	proc.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x10)
}

func main() {
	defer func() {
		if r := recover(); r != nil {
			msg := fmt.Sprintf("%v\n%s", r, debug.Stack())
			exe, _ := os.Executable()
			os.WriteFile(filepath.Join(filepath.Dir(exe), "crash.log"), []byte(msg), 0644)
			crashBox("程序出错，详情已写入同目录 crash.log：\n" + fmt.Sprintf("%v", r))
		}
	}()
	// 命令行模式：MuseSwitcher.exe -SwitchTo Work
	if len(os.Args) >= 3 && os.Args[1] == "-SwitchTo" {
		// 无窗口时也需要 mainWin 给对话框，先建隐藏窗口走正常流程
	}
	var mw *walk.MainWindow
	err := MainWindow{
		AssignTo: &mw,
		Title:    "Muse 官方版账号切换器",
		Size:     Size{Width: 560, Height: 620},
		MinSize:  Size{Width: 540, Height: 580},
		Layout:   VBox{Margins: Margins{Left: 16, Top: 14, Right: 16, Bottom: 14}, Spacing: 10},
		Font:     Font{Family: "Microsoft YaHei", PointSize: 10},
		Background: VerticalGradientBrush{Stops: []walk.GradientStop{{Offset: 0, Color: walk.RGB(219, 234, 254)}, {Offset: 1, Color: walk.RGB(237, 233, 254)}}},
		Children: []Widget{
			Label{MinSize: Size{Width: 500, Height: 34}, Background: TransparentBrush{}, Text: "账号切换", Font: Font{Family: "Microsoft YaHei", PointSize: 16, Bold: false}, TextColor: walk.RGB(15, 23, 42)},
			Label{MinSize: Size{Width: 500, Height: 24}, Background: TransparentBrush{}, Text: "点卡片即切换，官方版会关闭后自动重开", Font: Font{Family: "Microsoft YaHei", PointSize: 10}, TextColor: walk.RGB(100, 116, 139)},
			CustomWidget{
				AssignTo:            &cardsWidget,
				PaintMode:           PaintBuffered,
				InvalidatesOnResize: true,
				MinSize:             Size{Width: 400, Height: 180},
				Paint:               paintCards,
				OnMouseMove: func(x, y int, button walk.MouseButton) {
					idx := cardIndexAt(y)
					if idx != hoverIndex {
						hoverIndex = idx
						if cardsWidget != nil {
							cardsWidget.Invalidate()
						}
					}
				},
				OnMouseDown: func(x, y int, button walk.MouseButton) {
					if button != walk.LeftButton {
						return
					}
					if idx := cardIndexAt(y); idx >= 0 && idx < len(cards) {
						switchAccount(cards[idx].account)
					}
				},
			},
			CustomWidget{
				AssignTo:            &buttonsWidget,
				PaintMode:           PaintBuffered,
				InvalidatesOnResize: true,
				MinSize:             Size{Width: 400, Height: 104},
				Paint:               paintButtons,
				OnMouseMove: func(x, y int, button walk.MouseButton) {
					idx := buttonIndexAt(x, y)
					if idx != hoverButton {
						hoverButton = idx
						if buttonsWidget != nil {
							buttonsWidget.Invalidate()
						}
					}
				},
				OnMouseDown: func(x, y int, button walk.MouseButton) {
					if button != walk.LeftButton {
						return
					}
					switch buttonIndexAt(x, y) {
					case 0:
						addAccount()
					case 1:
						renameCurrent()
					case 2:
						backupCurrent()
					case 3:
						startOfficial()
					case 4:
						identityDiagnostic()
					}
				},
			},
			TextEdit{AssignTo: &logBox, ReadOnly: true, VScroll: true, MinSize: Size{Height: 140}, Font: Font{Family: "Microsoft YaHei", PointSize: 9}, TextColor: walk.RGB(71, 85, 105), Background: SolidColorBrush{Color: walk.RGB(248, 250, 255)}},
		},
	}.Create()
	if err != nil {
		panic(err)
	}
	mainWin = mw
	for _, id := range []int{1, 2, 101, 102} {
		if ico, err := walk.NewIconFromResourceId(id); err == nil {
			mw.SetIcon(ico)
			break
		}
	}
	setupTray(mw)
	refreshButtons()
	state := loadState()
	firstRun := !exists(stateFile)
	if firstRun {
		saveState(state)
	}
	logMsg("切换器启动，目前账号：" + state.Current)
	if firstRun {
		logMsg(fmt.Sprintf("首次执行：假设官方版目前登录的是「%s」，不是的话请按「改名当前账号」", state.Current))
	}
	if len(os.Args) >= 3 && os.Args[1] == "-SwitchTo" {
		target := os.Args[2]
		st := loadState()
		found := false
		for _, a := range st.Accounts {
			if a == target {
				found = true
			}
		}
		if !found {
			st.Accounts = append(st.Accounts, target)
			saveState(st)
			refreshButtons()
		}
		switchAccount(target)
	}
	mw.Run()
}
