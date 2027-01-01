@echo off
cd /d "%~dp0source"
where go.exe >nul 2>nul || (
 echo Install Go from https://go.dev/dl/ and run BUILD.cmd again.
 pause
 exit /b 1
)
go run ./cmd/makeicon || goto fail
go run github.com/akavel/rsrc@v0.10.2 -arch amd64 -ico app.ico -o icon_windows_amd64.syso || goto fail
go test ./... || goto fail
set CGO_ENABLED=0
set GOOS=windows
set GOARCH=amd64
go build -buildvcs=false -trimpath -ldflags "-s -w -H windowsgui" -o ..\StreamSvodka.exe . || goto fail
echo Build complete.
pause
exit /b 0
:fail
echo Build failed.
pause
exit /b 1
