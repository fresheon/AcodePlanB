package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	comdlg32 = syscall.NewLazyDLL("comdlg32.dll")

	createWindow   = user32.NewProc("CreateWindowExW")
	defaultWindow  = user32.NewProc("DefWindowProcW")
	sendMessage    = user32.NewProc("SendMessageW")
	setWindowText  = user32.NewProc("SetWindowTextW")
	enableWindow   = user32.NewProc("EnableWindow")
	messageBox     = user32.NewProc("MessageBoxW")
	dialogError    = comdlg32.NewProc("CommDlgExtendedError")
	openFileDialog = comdlg32.NewProc("GetOpenFileNameW")
	saveFileDialog = comdlg32.NewProc("GetSaveFileNameW")
)

const (
	openTextID = iota + 100
	openRulesID
	replaceID
)

type windowClass struct {
	size, style                   uint32
	callback                      uintptr
	classExtra, windowExtra       int32
	instance, icon, cursor, brush uintptr
	menu, name                    *uint16
	smallIcon                     uintptr
}

type point struct{ x, y int32 }

type message struct {
	window         uintptr
	id             uint32
	wparam, lparam uintptr
	time           uint32
	location       point
	private        uint32
}

type fileDialog struct {
	size                         uint32
	owner, instance              uintptr
	filter, customFilter         *uint16
	maxCustomFilter, filterIndex uint32
	file                         *uint16
	maxFile                      uint32
	fileTitle                    *uint16
	maxFileTitle                 uint32
	initialDir, title            *uint16
	flags                        uint32
	fileOffset, extensionOffset  uint16
	defaultExtension             *uint16
	data, hook                   uintptr
	template                     *uint16
	reserved                     uintptr
	reservedFlags, extendedFlags uint32
}

type application struct {
	sourcePath, rulesPath                  string
	rules                                  map[rune]rune
	sourceLabel, rulesLabel, replaceButton uintptr
	instance, font                         uintptr
}

var app application

func wide(s string) *uint16 {
	return syscall.StringToUTF16Ptr(strings.ReplaceAll(s, "\x00", "�"))
}

func notify(owner uintptr, text string, flags uintptr) {
	messageBox.Call(owner, uintptr(unsafe.Pointer(wide(text))), uintptr(unsafe.Pointer(wide("TXT 批量替换"))), flags)
}

func chooseFile(owner uintptr, save bool, defaultPath string) (string, error) {
	buffer := make([]uint16, 32768)
	filter, _ := syscall.UTF16FromString("TXT 文本文件 (*.txt)")
	filter = append(filter, '*', '.', 't', 'x', 't', 0, 0)

	const (
		overwritePrompt = 0x00000002
		hideReadOnly    = 0x00000004
		noChangeDir     = 0x00000008
		pathMustExist   = 0x00000800
		fileMustExist   = 0x00001000
		explorer        = 0x00080000
	)
	dialog := fileDialog{
		owner: owner, filter: &filter[0], filterIndex: 1,
		file: &buffer[0], maxFile: uint32(len(buffer)),
		defaultExtension: wide("txt"),
		flags:            hideReadOnly | noChangeDir | pathMustExist | explorer,
	}
	dialog.size = uint32(unsafe.Sizeof(dialog))
	proc := openFileDialog
	if save {
		proc = saveFileDialog
		dialog.flags |= overwritePrompt
		dialog.initialDir = wide(filepath.Dir(defaultPath))
		dialog.title = wide("保存替换后的文本")
		filename, _ := syscall.UTF16FromString(filepath.Base(defaultPath))
		copy(buffer, filename)
	} else {
		dialog.flags |= fileMustExist
	}
	ok, _, _ := proc.Call(uintptr(unsafe.Pointer(&dialog)))
	runtime.KeepAlive(dialog)
	if ok != 0 {
		return syscall.UTF16ToString(buffer), nil
	}
	code, _, _ := dialogError.Call()
	if code != 0 {
		return "", fmt.Errorf("文件对话框出错（0x%X）", code)
	}
	return "", nil
}

func (a *application) addControl(owner uintptr, class, text string, style uintptr, x, y, width, height, id uintptr) uintptr {
	const visibleChild = 0x50000000
	control, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(wide(class))), uintptr(unsafe.Pointer(wide(text))),
		style|visibleChild, x, y, width, height, owner, id, a.instance, 0)
	sendMessage.Call(control, 0x0030, a.font, 1) // WM_SETFONT
	return control
}

func (a *application) selectInput(owner uintptr, id uint16) error {
	path, err := chooseFile(owner, false, "")
	if err != nil || path == "" {
		return err
	}
	content, _, err := readText(path)
	if err != nil {
		return err
	}
	if id == openTextID {
		a.sourcePath = path
		setWindowText.Call(a.sourceLabel, uintptr(unsafe.Pointer(wide("原文　"+path))))
	} else {
		rules, err := parseRules(content)
		if err != nil {
			return err
		}
		a.rulesPath, a.rules = path, rules
		label := fmt.Sprintf("规则（%d 条）　%s", len(rules), path)
		setWindowText.Call(a.rulesLabel, uintptr(unsafe.Pointer(wide(label))))
	}
	if a.sourcePath != "" && len(a.rules) > 0 {
		enableWindow.Call(a.replaceButton, 1)
	}
	return nil
}

func (a *application) replace(owner uintptr) error {
	content, encoding, err := readText(a.sourcePath)
	if err != nil {
		return err
	}
	result, count := replaceAll(content, a.rules)
	extension := filepath.Ext(a.sourcePath)
	defaultPath := strings.TrimSuffix(a.sourcePath, extension) + "_替换后.txt"
	path, err := chooseFile(owner, true, defaultPath)
	if err != nil || path == "" {
		return err
	}
	if err := saveResult(path, encodeText(result, encoding), a.sourcePath, a.rulesPath); err != nil {
		return err
	}
	notify(owner, fmt.Sprintf("已替换 %d 处。\r\n\r\n已保存到 %s", count, path), 0x40)
	return nil
}

func windowProc(window uintptr, id uint32, wparam, lparam uintptr) uintptr {
	switch id {
	case 0x0002: // WM_DESTROY
		user32.NewProc("PostQuitMessage").Call(0)
		return 0
	case 0x0111: // WM_COMMAND
		var err error
		switch command := uint16(wparam); command {
		case openTextID, openRulesID:
			err = app.selectInput(window, command)
		case replaceID:
			err = app.replace(window)
		}
		if err != nil {
			notify(window, err.Error(), 0x10)
		}
		return 0
	}
	result, _, _ := defaultWindow.Call(window, uintptr(id), wparam, lparam)
	return result
}

func main() {
	runtime.LockOSThread()
	app.instance, _, _ = kernel32.NewProc("GetModuleHandleW").Call(0)
	app.font, _, _ = gdi32.NewProc("GetStockObject").Call(17) // DEFAULT_GUI_FONT
	cursor, _, _ := user32.NewProc("LoadCursorW").Call(0, 32512)
	class := windowClass{
		callback: syscall.NewCallback(windowProc), instance: app.instance,
		cursor: cursor, brush: 16, name: wide("TxtBatchReplacementWindow"),
	}
	class.size = uint32(unsafe.Sizeof(class))
	atom, _, _ := user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&class)))
	if atom == 0 {
		notify(0, "无法注册应用窗口。", 0x10)
		return
	}
	const useDefault = 0x80000000
	window, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(class.name)), uintptr(unsafe.Pointer(wide("TXT 批量替换"))),
		0x00CA0000, useDefault, useDefault, 612, 240, 0, 0, app.instance, 0)
	if window == 0 {
		notify(0, "无法打开应用窗口。", 0x10)
		return
	}
	const tabStop = 0x00010000
	const pathLabel = 0x00008080 // SS_PATHELLIPSIS | SS_NOPREFIX
	open := app.addControl(window, "BUTTON", "打开原文 TXT…", tabStop, 20, 24, 140, 32, openTextID)
	app.sourceLabel = app.addControl(window, "STATIC", "尚未选择原文", pathLabel, 178, 32, 386, 24, 0)
	app.addControl(window, "BUTTON", "导入规则 TXT…", tabStop, 20, 74, 140, 32, openRulesID)
	app.rulesLabel = app.addControl(window, "STATIC", "尚未导入规则", pathLabel, 178, 82, 386, 24, 0)
	app.replaceButton = app.addControl(window, "BUTTON", "全部替换", tabStop, 20, 136, 140, 36, replaceID)
	enableWindow.Call(app.replaceButton, 0)
	user32.NewProc("ShowWindow").Call(window, 5)
	user32.NewProc("SetFocus").Call(open)

	getMessage := user32.NewProc("GetMessageW")
	isDialogMessage := user32.NewProc("IsDialogMessageW")
	translateMessage := user32.NewProc("TranslateMessage")
	dispatchMessage := user32.NewProc("DispatchMessageW")
	var msg message
	for {
		result, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(result) <= 0 {
			break
		}
		handled, _, _ := isDialogMessage.Call(window, uintptr(unsafe.Pointer(&msg)))
		if handled == 0 {
			translateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			dispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}
}
