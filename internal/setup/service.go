package setup

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/duongbui234/telegram-mcp-go/internal/fail"
	"github.com/duongbui234/telegram-mcp-go/internal/files"
)

const unit = "telegram-mcp-go.service"
const agent = "io.github.duongbui234.telegram-mcp-go"

func service(ctx context.Context, dir, exe, action string) error {
	switch action {
	case "install", "start", "restart":
		if _, err := HTTPToken(dir); err != nil {
			return err
		}
	case "stop", "status", "uninstall":
	default:
		return errors.New(usage)
	}
	run := func(name string, args ...string) error {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
		return cmd.Run()
	}
	if runtime.GOOS == "windows" {
		return windowsTask(ctx, exe, action)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	path, body, err := serviceFile(runtime.GOOS, home, dir, exe)
	if err != nil {
		return err
	}
	if action == "install" {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := files.CreatePrivate(path, body); err != nil && !os.IsExist(err) {
			return err
		}
	}
	if action == "install" || action == "restart" || action == "uninstall" {
		existing, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if string(existing) != body {
			return fmt.Errorf("refusing to %s a different service definition at %s", action, path)
		}
	}
	if runtime.GOOS == "linux" {
		switch action {
		case "install":
			if err := run("systemctl", "--user", "daemon-reload"); err != nil {
				return err
			}
			return run("systemctl", "--user", "enable", unit)
		case "uninstall":
			if err := run("systemctl", "--user", "disable", "--now", unit); err != nil {
				return err
			}
			if err := os.Remove(path); err != nil {
				return err
			}
			return run("systemctl", "--user", "daemon-reload")
		default:
			return run("systemctl", "--user", "--no-pager", action, unit)
		}
	}
	domain := "gui/" + strconv.Itoa(os.Getuid())
	target := domain + "/" + agent
	loaded := func() bool { return exec.CommandContext(ctx, "launchctl", "print", target).Run() == nil }
	switch action {
	case "install", "start":
		if !loaded() {
			return run("launchctl", "bootstrap", domain, path)
		}
		return run("launchctl", "kickstart", target)
	case "restart":
		if loaded() {
			if err := run("launchctl", "bootout", target); err != nil {
				return err
			}
		}
		return run("launchctl", "bootstrap", domain, path)
	case "status":
		return run("launchctl", "print", target)
	case "stop":
		return run("launchctl", "bootout", target)
	default:
		if loaded() {
			if err := run("launchctl", "bootout", target); err != nil {
				return err
			}
		}
		return os.Remove(path)
	}
}

func serviceFile(platform, home, dir, exe string) (string, string, error) {
	if strings.ContainsAny(exe, "\r\n") {
		return "", "", fail.Invalid
	}
	switch platform {
	case "linux":
		path := filepath.Join(filepath.Dir(dir), "systemd", "user", unit)
		escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%", "$", "$$").Replace(exe)
		return path, `[Unit]
Description=Telegram MCP Go

[Service]
ExecStart="` + escaped + `" service run
Restart=on-failure
RestartSec=10
UMask=0077
NoNewPrivileges=true

[Install]
WantedBy=default.target
`, nil
	case "darwin":
		var escaped strings.Builder
		if err := xml.EscapeText(&escaped, []byte(exe)); err != nil {
			return "", "", err
		}
		path := filepath.Join(home, "Library", "LaunchAgents", agent+".plist")
		return path, `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>Label</key><string>` + agent + `</string>
<key>ProgramArguments</key><array><string>` + escaped.String() + `</string><string>service</string><string>run</string></array>
<key>RunAtLoad</key><true/>
<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
<key>ThrottleInterval</key><integer>10</integer>
</dict></plist>
`, nil
	default:
		return "", "", errors.New("Service installation requires Linux, macOS or Windows")
	}
}

// windowlessProgram names the copy of exe built without a console window.
func windowlessProgram(exe string) string {
	return strings.TrimSuffix(exe, ".exe") + "-service.exe"
}

// Run at interactive logon so the task uses the same AppData and session as login.
// A console program would open a window there, and closing it stops the service,
// so the task prefers the windowless copy when it sits next to exe.
func windowsTask(ctx context.Context, exe, action string) error {
	windowless := windowlessProgram(exe)
	program := exe
	if info, err := os.Stat(windowless); err == nil && info.Mode().IsRegular() {
		program = windowless
	}
	script := `
$ErrorActionPreference = 'Stop'
$user = [Security.Principal.WindowsIdentity]::GetCurrent()
$name = 'Telegram MCP Go - ' + $user.User.Value
$task = Get-ScheduledTask -TaskName $name -TaskPath '\' -ErrorAction SilentlyContinue
if ($task -and ($task.Actions.Count -ne 1 -or $task.Actions[0].Execute -notin $env:TG_MCP_EXE,$env:TG_MCP_WINDOWLESS -or $task.Actions[0].Arguments -ne 'service run')) { throw 'Existing task belongs to a different installation' }
if (!$task -and $env:TG_MCP_ACTION -ne 'install') { throw 'Task is not installed' }
if ($task -and $task.Actions[0].Execute -ne $env:TG_MCP_PROGRAM -and $env:TG_MCP_ACTION -in 'install','start','restart') {
 $task = Set-ScheduledTask -TaskName $name -TaskPath '\' -Action (New-ScheduledTaskAction -Execute $env:TG_MCP_PROGRAM -Argument 'service run')
}
function Stop-Telegram {
 # The task leaves Running before its process exits, and the process holds the session until then.
 $old = Get-CimInstance Win32_Process | Where-Object { $_.ExecutablePath -in $env:TG_MCP_EXE,$env:TG_MCP_WINDOWLESS -and $_.CommandLine -match 'service run\s*$' }
 Stop-ScheduledTask -InputObject $task
 foreach ($p in $old) { Wait-Process -Id $p.ProcessId -Timeout 10 -ErrorAction SilentlyContinue }
 if ($old | Where-Object { Get-Process -Id $_.ProcessId -ErrorAction SilentlyContinue }) { throw 'Telegram MCP Go did not stop' }
}
function Start-Telegram {
 Start-ScheduledTask -InputObject $task
 Start-Sleep -Seconds 2
 if ((Get-ScheduledTask -TaskName $name -TaskPath '\').State -ne 'Running') { throw 'Telegram MCP Go stopped right after starting. To see why, run: telegram-mcp-go service run' }
}
switch ($env:TG_MCP_ACTION) {
 'install' {
  if (!$task) {
   $action = New-ScheduledTaskAction -Execute $env:TG_MCP_PROGRAM -Argument 'service run'
   $trigger = New-ScheduledTaskTrigger -AtLogOn -User $user.Name
   $principal = New-ScheduledTaskPrincipal -UserId $user.Name -LogonType Interactive -RunLevel Limited
   $settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1) -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries
   Register-ScheduledTask -TaskName $name -Action $action -Trigger $trigger -Principal $principal -Settings $settings
  }
 }
 'start' { Start-Telegram }
 'restart' { Stop-Telegram; Start-Telegram }
 'stop' { Stop-Telegram }
 'status' { $task | Select-Object TaskName,State }
 'uninstall' {
  Stop-Telegram
  Unregister-ScheduledTask -InputObject $task -Confirm:$false
 }
}
`
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "TG_MCP_ACTION="+action, "TG_MCP_EXE="+exe, "TG_MCP_WINDOWLESS="+windowless, "TG_MCP_PROGRAM="+program)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	return cmd.Run()
}
