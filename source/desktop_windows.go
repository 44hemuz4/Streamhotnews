//go:build windows

package main

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var mainWindow atomic.Uintptr
var processMemoryInfo = syscall.NewLazyDLL("psapi.dll").NewProc("GetProcessMemoryInfo")

func requestExit() {
	if h := mainWindow.Load(); h != 0 {
		user.NewProc("PostMessageW").Call(h, 0x0010, 0, 0)
	}
}
func encodedPS(s string) string {
	u := utf16.Encode([]rune(s))
	b := make([]byte, len(u)*2)
	for i, v := range u {
		binary.LittleEndian.PutUint16(b[i*2:], v)
	}
	return base64.StdEncoding.EncodeToString(b)
}
func psCommand(ctx context.Context, script string, vars ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, "powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-EncodedCommand", encodedPS(script))
	c.Env = append(os.Environ(), vars...)
	configureCommand(c)
	return c
}
func createShortcut() (string, error) {
	exe, e := os.Executable()
	if e != nil {
		return "", e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	c := psCommand(ctx, `$ErrorActionPreference='Stop'; $p=[Environment]::GetFolderPath('DesktopDirectory'); if (!$p -or !(Test-Path -LiteralPath $p)) { throw 'Desktop folder not found' }; $file=Join-Path $p 'СтримСводка.lnk'; $s=(New-Object -ComObject WScript.Shell).CreateShortcut($file); $s.TargetPath=$env:SVODKA_EXE; $s.WorkingDirectory=[IO.Path]::GetDirectoryName($env:SVODKA_EXE); $s.IconLocation=$env:SVODKA_EXE+',0'; $s.Description='СтримСводка — OBS'; $s.Save(); if (!(Test-Path -LiteralPath $file)) {throw 'Shortcut was not saved'}; Write-Output 'OK'`, "SVODKA_EXE="+exe)
	b, e := c.CombinedOutput()
	if e != nil {
		return "", fmt.Errorf("Не удалось создать ярлык: %v %s", e, cut(string(b), 300))
	}
	if !strings.Contains(string(b), "OK") {
		return "", fmt.Errorf("Создание ярлыка не подтверждено")
	}
	return "Ярлык «СтримСводка» создан на рабочем столе.", nil
}
func launchInstaller(target, staged, sum string) error {
	if filepath.Dir(target) != filepath.Dir(staged) {
		return fmt.Errorf("Обновление находится вне папки приложения")
	}
	script := `$ErrorActionPreference='Stop'
 $target=$env:SVODKA_TARGET; $staged=$env:SVODKA_STAGE; $dir=[IO.Path]::GetDirectoryName($target); $log=Join-Path $dir 'update-result.txt'; $backup=$target+'.previous'
 try {
   Wait-Process -Id ([int]$env:SVODKA_PID) -Timeout 45 -ErrorAction SilentlyContinue
   if(Get-Process -Id ([int]$env:SVODKA_PID) -ErrorAction SilentlyContinue){throw 'Application did not close'}
   if((Get-FileHash -LiteralPath $staged -Algorithm SHA256).Hash -ne $env:SVODKA_HASH){throw 'SHA256 mismatch'}
   if(Test-Path -LiteralPath $backup){Remove-Item -LiteralPath $backup -Force}
   Move-Item -LiteralPath $target -Destination $backup -ErrorAction Stop
   try { Move-Item -LiteralPath $staged -Destination $target -ErrorAction Stop; Start-Process -FilePath $target -WorkingDirectory $dir -ErrorAction Stop }
   catch { if(Test-Path -LiteralPath $target){Remove-Item -LiteralPath $target -Force}; Move-Item -LiteralPath $backup -Destination $target -Force; Start-Process -FilePath $target -WorkingDirectory $dir; throw }
   [IO.File]::WriteAllText($log,'Обновление установлено. Предыдущий EXE сохранён рядом.',[Text.Encoding]::UTF8)
 } catch { [IO.File]::WriteAllText($log,('Ошибка обновления: '+$_.Exception.Message),[Text.Encoding]::UTF8) }
 finally { if(Test-Path -LiteralPath $staged){Remove-Item -LiteralPath $staged -Force -ErrorAction SilentlyContinue} }`
	c := psCommand(context.Background(), script, "SVODKA_TARGET="+target, "SVODKA_STAGE="+staged, "SVODKA_HASH="+sum, "SVODKA_PID="+strconv.Itoa(os.Getpid()))
	if e := c.Start(); e != nil {
		return e
	}
	return c.Process.Release()
}
func workingSetMB() float64 {
	type pmc struct {
		Size, PageFaultCount                                                                                                                                                   uint32
		PeakWorkingSetSize, WorkingSetSize, QuotaPeakPagedPoolUsage, QuotaPagedPoolUsage, QuotaPeakNonPagedPoolUsage, QuotaNonPagedPoolUsage, PagefileUsage, PeakPagefileUsage uintptr
	}
	var m pmc
	m.Size = uint32(unsafe.Sizeof(m))
	h, _, _ := kernel.NewProc("GetCurrentProcess").Call()
	r, _, _ := processMemoryInfo.Call(h, uintptr(unsafe.Pointer(&m)), uintptr(m.Size))
	runtime.KeepAlive(&m)
	if r == 0 {
		return 0
	}
	return float64(m.WorkingSetSize) / (1024 * 1024)
}

func launchPreview(exe string) error {
	script := `$ErrorActionPreference='Stop'
 try {
 Wait-Process -Id ([int]$env:SVODKA_PID) -Timeout 45 -ErrorAction SilentlyContinue
 if(Get-Process -Id ([int]$env:SVODKA_PID) -ErrorAction SilentlyContinue){throw 'Application did not close'}
 Start-Process -FilePath $env:SVODKA_BETA -WorkingDirectory ([IO.Path]::GetDirectoryName($env:SVODKA_BETA))
 } catch { Add-Type -AssemblyName System.Windows.Forms; [System.Windows.Forms.MessageBox]::Show($_.Exception.Message,'StreamSvodka Beta') }`
	c := psCommand(context.Background(), script, "SVODKA_BETA="+exe, "SVODKA_PID="+strconv.Itoa(os.Getpid()))
	if e := c.Start(); e != nil {
		return e
	}
	return c.Process.Release()
}
