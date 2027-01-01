//go:build windows

package main

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var (
	winmm         = syscall.NewLazyDLL("winmm.dll")
	waveOpen      = winmm.NewProc("waveInOpen")
	wavePrepare   = winmm.NewProc("waveInPrepareHeader")
	waveAdd       = winmm.NewProc("waveInAddBuffer")
	waveStart     = winmm.NewProc("waveInStart")
	waveReset     = winmm.NewProc("waveInReset")
	waveUnprepare = winmm.NewProc("waveInUnprepareHeader")
	waveClose     = winmm.NewProc("waveInClose")
	waveNum       = winmm.NewProc("waveInGetNumDevs")
	waveCaps      = winmm.NewProc("waveInGetDevCapsW")
	user          = syscall.NewLazyDLL("user32.dll")
	kernel        = syscall.NewLazyDLL("kernel32.dll")
	shell         = syscall.NewLazyDLL("shell32.dll")
)

type waveFormat struct {
	Tag, Channels      uint16
	Rate, Avg          uint32
	Align, Bits, Extra uint16
}
type waveHeader struct {
	Data             uintptr
	Length, Recorded uint32
	User             uintptr
	Flags, Loops     uint32
	Next, Reserved   uintptr
}
type caps struct {
	Mid, Pid           uint16
	Version            uint32
	Name               [32]uint16
	Formats            uint32
	Channels, Reserved uint16
}

func devices() []Device {
	list := []Device{{-1, "Микрофон Windows по умолчанию"}}
	n, _, _ := waveNum.Call()
	for i := uintptr(0); i < n; i++ {
		var c caps
		r, _, _ := waveCaps.Call(i, uintptr(unsafe.Pointer(&c)), unsafe.Sizeof(c))
		if r == 0 {
			list = append(list, Device{int(i), syscall.UTF16ToString(c.Name[:])})
		}
	}
	return list
}
func capture(ctx context.Context, device, seconds int, out chan<- []int16, recycle chan []int16) error {
	var h uintptr
	f := waveFormat{1, 1, 16000, 32000, 2, 16, 0}
	dev := uintptr(uint32(device))
	r, _, _ := waveOpen.Call(uintptr(unsafe.Pointer(&h)), dev, uintptr(unsafe.Pointer(&f)), 0, 0, 0)
	if r != 0 {
		return fmt.Errorf("Не удалось открыть микрофон (WinMM %d). Проверьте разрешение на микрофон и выбранное устройство", r)
	}
	defer waveClose.Call(h)
	const count = 4
	const length = 3200
	headers := make([]waveHeader, count)
	buffers := make([][]int16, count)
	var pin runtime.Pinner
	defer pin.Unpin()
	prepared := 0
	defer func() {
		waveReset.Call(h)
		for i := 0; i < prepared; i++ {
			waveUnprepare.Call(h, uintptr(unsafe.Pointer(&headers[i])), unsafe.Sizeof(headers[i]))
		}
	}()
	for i := 0; i < count; i++ {
		buffers[i] = make([]int16, length)
		pin.Pin(&buffers[i][0])
		pin.Pin(&headers[i])
		headers[i].Data = uintptr(unsafe.Pointer(&buffers[i][0]))
		headers[i].Length = length * 2
		p := uintptr(unsafe.Pointer(&headers[i]))
		r, _, _ = wavePrepare.Call(h, p, unsafe.Sizeof(headers[i]))
		if r != 0 {
			return fmt.Errorf("Подготовка микрофона: %d", r)
		}
		prepared++
		r, _, _ = waveAdd.Call(h, p, unsafe.Sizeof(headers[i]))
		if r != 0 {
			return fmt.Errorf("Буфер микрофона: %d", r)
		}
	}
	r, _, _ = waveStart.Call(h)
	if r != 0 {
		return fmt.Errorf("Запуск микрофона: %d", r)
	}
	tick := time.NewTicker(60 * time.Millisecond)
	defer tick.Stop()
	target := seconds * 16000
	pcm := <-recycle
	idx := 0
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
		for j := 0; j < count; j++ {
			i := idx
			if headers[i].Flags&1 == 0 {
				break
			}
			n := int(headers[i].Recorded / 2)
			if n > length {
				n = length
			}
			for _, sample := range buffers[i][:n] {
				pcm = append(pcm, sample)
				if len(pcm) == target {
					// Keep one pending segment, drop new blocks if inference is behind.
					select {
					case spare := <-recycle:
						select {
						case out <- pcm:
							pcm = spare[:0]
						default:
							recycle <- spare
							pcm = pcm[:0]
						}
					default:
						pcm = pcm[:0]
					}
				}
			}
			headers[i].Recorded = 0
			r, _, _ = waveAdd.Call(h, uintptr(unsafe.Pointer(&headers[i])), unsafe.Sizeof(headers[i]))
			if r != 0 {
				return fmt.Errorf("Повтор буфера микрофона: %d", r)
			}
			idx = (idx + 1) % count
		}
	}
}
func configureCommand(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000 | 0x00004000}
}

var strings16 = map[string]*uint16{}

func wide(s string) uintptr {
	p := strings16[s]
	if p == nil {
		p, _ = syscall.UTF16PtrFromString(s)
		strings16[s] = p
	}
	return uintptr(unsafe.Pointer(p))
}
func showError(s string) {
	user.NewProc("MessageBoxW").Call(0, wide(s), wide("СтримСводка"), 0x10)
}
func openURL(url string) { shell.NewProc("ShellExecuteW").Call(0, wide("open"), wide(url), 0, 0, 1) }

// Native companion window controls the process lifecycle; the dashboard opens in the browser.
type wc struct {
	Size, Style                                                uint32
	Proc                                                       uintptr
	ClsExtra, WndExtra                                         int32
	Instance, Icon, Cursor, Background, Menu, Class, SmallIcon uintptr
}
type msg struct {
	Hwnd           uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	X, Y           int32
	Private        uint32
}

func platformUI(a *App) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	inst, _, _ := kernel.NewProc("GetModuleHandleW").Call(0)
	class, _ := syscall.UTF16PtrFromString("StreamSvodkaWindow")
	var h uintptr
	def := user.NewProc("DefWindowProcW")
	proc := syscall.NewCallback(func(hwnd uintptr, m uint32, w, l uintptr) uintptr {
		switch m {
		case 0x0111:
			switch w & 0xffff {
			case 1:
				openURL(baseURL + "/")
			case 2:
				a.demo()
			case 3:
				a.stop()
			case 4:
				user.NewProc("DestroyWindow").Call(hwnd)
			}
			return 0
		case 0x0002:
			user.NewProc("PostQuitMessage").Call(0)
			return 0
		}
		r, _, _ := def.Call(hwnd, uintptr(m), w, l)
		return r
	})
	cursor, _, _ := user.NewProc("LoadCursorW").Call(0, 32512)
	icon, _, _ := user.NewProc("LoadImageW").Call(inst, 1, 1, 0, 0, 0x40)
	small, _, _ := user.NewProc("LoadImageW").Call(inst, 1, 1, 16, 16, 0)
	w := wc{Size: uint32(unsafe.Sizeof(wc{})), Proc: proc, Instance: inst, Cursor: cursor, Icon: icon, SmallIcon: small, Background: 6, Class: uintptr(unsafe.Pointer(class))}
	atom, _, _ := user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&w)))
	if atom == 0 {
		showError("Не удалось создать окно приложения.")
		return
	}
	create := user.NewProc("CreateWindowExW")
	h, _, _ = create.Call(0, uintptr(unsafe.Pointer(class)), wide("СтримСводка • OBS"), 0x00CA0000, 0x80000000, 0x80000000, 500, 270, 0, 0, inst, 0)
	if h == 0 {
		showError("Не удалось открыть окно приложения.")
		return
	}
	mainWindow.Store(h)
	defer mainWindow.Store(0)
	add := func(kind, label string, x, y, ww, hh int, id uintptr) {
		ch, _, _ := create.Call(0, wide(kind), wide(label), 0x50000000, uintptr(x), uintptr(y), uintptr(ww), uintptr(hh), h, id, inst, 0)
		font, _, _ := syscall.NewLazyDLL("gdi32.dll").NewProc("GetStockObject").Call(17)
		user.NewProc("SendMessageW").Call(ch, 0x0030, font, 1)
	}
	add("STATIC", "СтримСводка  •  v"+version, 20, 18, 440, 24, 0)
	add("STATIC", "Панель управления открывается в браузере.", 20, 49, 440, 24, 0)
	add("STATIC", "Закрытие этого окна завершает запись и сервер.", 20, 75, 440, 24, 0)
	add("BUTTON", "Панель управления", 20, 110, 220, 36, 1)
	add("BUTTON", "Тестовый эфир", 250, 110, 210, 36, 2)
	add("BUTTON", "На паузу", 20, 156, 220, 36, 3)
	add("BUTTON", "Выйти", 250, 156, 210, 36, 4)
	user.NewProc("ShowWindow").Call(h, 5)
	user.NewProc("UpdateWindow").Call(h)
	openURL(baseURL + "/")
	var m msg
	for {
		r, _, _ := user.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		user.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&m)))
		user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
	}
}
