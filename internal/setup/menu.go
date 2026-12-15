package setup

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/duongbui234/telegram-mcp-go/internal/app"
	"github.com/duongbui234/telegram-mcp-go/internal/config"
	"github.com/duongbui234/telegram-mcp-go/internal/console"
	"github.com/duongbui234/telegram-mcp-go/internal/transport"
)

const apps = "1  Codex CLI\n2  Claude Code\n3  Claude Desktop\n4  T3 Code"

type terminalMenu struct {
	dir, exe, endpoint string
	input              *bufio.Reader
	out                io.Writer
	vi                 bool
}

// Menu manages the shared service from an interactive terminal.
func Menu(ctx context.Context, dir string, args []string) error {
	vi := strings.HasPrefix(strings.ToLower(os.Getenv("LANG")), "vi")
	if len(args) > 1 {
		if len(args) != 2 {
			return errors.New(Usage)
		}
		switch args[1] {
		case "--vi":
			vi = true
		case "--en":
			vi = false
		case "-h", "--help":
			fmt.Fprintln(os.Stderr, Usage)
			return nil
		default:
			return errors.New(Usage)
		}
	}
	if !console.Private() {
		return errors.New("Open a terminal to use the setup menu")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	m := terminalMenu{dir, exe, Endpoint, bufio.NewReader(os.Stdin), os.Stderr, vi}
	return m.run(ctx)
}

func (m *terminalMenu) say(en, vi string, args ...any) {
	if m.vi {
		en = vi
	}
	fmt.Fprintf(m.out, en+"\n", args...)
}

func (m *terminalMenu) choose() (string, error) {
	fmt.Fprint(m.out, "> ")
	line, err := m.input.ReadString('\n')
	return strings.ToLower(strings.TrimSpace(line)), err
}

func (m *terminalMenu) run(ctx context.Context) error {
	fmt.Fprintln(m.out, "\n── Telegram MCP Go ──")
	if _, err := os.Stat(filepath.Join(m.dir, ".env")); os.IsNotExist(err) {
		m.say("Press Enter to start setup.", "Nhấn Enter để bắt đầu cài đặt.")
	} else {
		tools, err := m.check(ctx)
		m.showStatus(tools, err)
	}
	for ctx.Err() == nil {
		m.say(
			"\n1  Set up and connect         2  Connect another app\n3  Start the service          4  Stop the service\n5  Check the connection       6  Tool permissions\nV  Tiếng Việt / English       0  Exit",
			"\n1  Cài đặt và kết nối       2  Kết nối thêm ứng dụng\n3  Bật dịch vụ              4  Dừng dịch vụ\n5  Kiểm tra kết nối         6  Quyền truy cập\nV  Tiếng Việt / English     0  Thoát",
		)
		choice, err := m.choose()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch choice {
		case "0", "q":
			return nil
		case "v":
			m.vi = !m.vi
		case "1", "":
			err = m.firstRun(ctx)
		case "2":
			err = m.connectApp(ctx)
		case "3":
			err = m.startService(ctx)
		case "4":
			err = service(ctx, m.dir, m.exe, "stop")
			if err == nil {
				m.say("Service stopped.", "Đã dừng dịch vụ.")
			}
		case "5":
			tools, checkErr := m.check(ctx)
			m.showStatus(tools, checkErr)
		case "6":
			err = m.changeToolAccess(ctx)
		default:
			m.say("Choose an option from the menu.", "Chọn một mục trong menu.")
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			m.say("Could not complete this step. %v", "Chưa hoàn tất bước này. %v", err)
		}
	}
	return ctx.Err()
}

func (m *terminalMenu) firstRun(ctx context.Context) error {
	_, checkErr := m.check(ctx)
	if checkErr == nil {
		return m.connectApp(ctx)
	}
	if errors.Is(checkErr, transport.ErrUnauthorized) {
		if err := m.startService(ctx); err != nil {
			return err
		}
		return m.connectApp(ctx)
	}
	m.say("\n[1/4] Telegram application credentials", "\n[1/4] Thông tin ứng dụng Telegram")
	if _, err := os.Stat(filepath.Join(m.dir, ".env")); os.IsNotExist(err) &&
		(os.Getenv("TELEGRAM_API_ID") == "" || os.Getenv("TELEGRAM_API_HASH") == "") {
		m.say("Sign in at https://my.telegram.org/apps. Open API development tools and copy the API ID and API hash. Press Enter to open the page, or Q to go back.",
			"Đăng nhập tại https://my.telegram.org/apps. Chọn API development tools rồi lấy API ID và API hash. Nhấn Enter để mở trang hoặc Q để quay lại.")
		choice, err := m.choose()
		if err != nil || choice == "q" {
			return err
		}
		openTelegramApps(ctx)
	}
	if err := prepare(m.dir, os.Getenv); err != nil {
		return err
	}
	cfg, err := config.Load(m.dir, os.Environ())
	if err != nil {
		return err
	}
	m.say("\n[2/4] Telegram sign-in", "\n[2/4] Đăng nhập Telegram")
	m.say("On your phone, open Telegram → Settings → Devices → Link Desktop Device. Press Enter for a QR code, P to sign in with your phone number, or Q to go back.",
		"Trên điện thoại, mở Telegram → Cài đặt → Thiết bị → Liên kết thiết bị máy tính. Nhấn Enter để quét QR, P để dùng số điện thoại hoặc Q để quay lại.")
	method, err := m.choose()
	if err != nil || method == "q" {
		return err
	}
	if method != "" && method != "p" {
		return errors.New("Choose Enter, P or Q")
	}
	if err := app.Login(ctx, cfg, "default", method == ""); err != nil {
		return err
	}
	m.say("\n[3/4] Start the shared service", "\n[3/4] Bật dịch vụ dùng chung")
	if err := m.startService(ctx); err != nil {
		return err
	}
	m.say("\n[4/4] Connect your first app", "\n[4/4] Kết nối ứng dụng đầu tiên")
	return m.connectApp(ctx)
}

func (m *terminalMenu) check(ctx context.Context) (int, error) {
	token, err := HTTPToken(m.dir)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return transport.Check(ctx, m.endpoint, token)
}

func (m *terminalMenu) showStatus(tools int, err error) {
	if err != nil {
		m.say("Service: unavailable (%v)", "Dịch vụ: chưa kết nối được (%v)", err)
		if errors.Is(err, transport.ErrUnauthorized) {
			m.say("Press 3 to reload the local MCP token.", "Nhấn 3 để dịch vụ nạp lại token MCP.")
		}
		return
	}
	m.say("Service: connected · %d tools", "Dịch vụ: đã kết nối · %d tool", tools)
}

func (m *terminalMenu) startService(ctx context.Context) error {
	tools, checkErr := m.check(ctx)
	switch {
	case checkErr == nil:
		m.showStatus(tools, nil)
		return nil
	case errors.Is(checkErr, transport.ErrUnauthorized):
		m.say("Restarting the service to reload the local MCP token.", "Đang khởi động lại dịch vụ để nạp token MCP.")
		if err := service(ctx, m.dir, m.exe, "restart"); err != nil {
			return fmt.Errorf("cannot reload the MCP token: %w", err)
		}
	default:
		if err := service(ctx, m.dir, m.exe, "install"); err != nil {
			return err
		}
		if runtime.GOOS != "darwin" {
			if err := service(ctx, m.dir, m.exe, "start"); err != nil {
				return err
			}
		}
	}
	tools, err := m.waitForService(ctx)
	if err == nil {
		m.showStatus(tools, nil)
	}
	return err
}

func (m *terminalMenu) waitForService(ctx context.Context) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	for {
		tools, err := m.check(ctx)
		if err == nil {
			return tools, nil
		}
		if errors.Is(err, transport.ErrUnauthorized) {
			return 0, fmt.Errorf("%s still rejects the local MCP token: %w", m.endpoint, err)
		}
		select {
		case <-ctx.Done():
			return 0, fmt.Errorf("service did not respond at %s: %w", m.endpoint, err)
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (m *terminalMenu) connectApp(ctx context.Context) error {
	m.say("Choose an app, or 0 to go back.", "Chọn ứng dụng hoặc nhập 0 để quay lại.")
	fmt.Fprintln(m.out, apps)
	choice, err := m.choose()
	if err != nil {
		return err
	}
	switch choice {
	case "", "0", "q":
		return nil
	case "4":
		m.say("In T3 Code, add a local MCP server named telegram. Set Command to %s, add bridge as its single argument, then reopen the conversation.",
			"Trong T3 Code, thêm MCP server local tên telegram. Đặt Command là %s, thêm bridge làm tham số duy nhất rồi mở lại cuộc trò chuyện.", m.exe)
		return nil
	case "1", "2", "3":
		client := map[string]string{"1": "codex", "2": "claude-code", "3": "claude-desktop"}[choice]
		if _, err := HTTPToken(m.dir); err != nil {
			return err
		}
		if err := configure(ctx, filepath.Dir(m.dir), m.exe, client, os.Getenv); err != nil {
			return err
		}
		m.say("Telegram added to %s. Reopen the app to load it.", "Đã thêm Telegram vào %s. Mở lại ứng dụng để nạp cấu hình.", client)
		return nil
	default:
		return errors.New("Choose an app from the list")
	}
}

func openTelegramApps(ctx context.Context) {
	url := "https://my.telegram.org/apps"
	var command *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		command = exec.CommandContext(ctx, "open", url)
	case "windows":
		command = exec.CommandContext(ctx, "rundll32.exe", "url.dll,FileProtocolHandler", url)
	default:
		command = exec.CommandContext(ctx, "xdg-open", url)
	}
	// The URL is printed in the menu even on systems without a browser opener.
	if err := command.Start(); err == nil {
		go func() { _ = command.Wait() }()
	}
}
