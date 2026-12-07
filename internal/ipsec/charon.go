package ipsec

import (
	"bufio"
	"context"
	_ "embed"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"text/template"
	"time"
)

//go:embed strongswan.conf
var strongswanConf string

var strongswanConfTemplate = template.Must(template.New("strongswan.conf").Parse(strongswanConf))

const (
	CharonPath       = "/usr/lib/ipsec/charon"
	charonMinBackoff = time.Second
	charonMaxBackoff = 30 * time.Second
	charonStable     = time.Minute
	charonStopGrace  = 10 * time.Second
	charonLastLines  = 5
)

type Charon struct {
	Path   string
	Socket string
	Logger *slog.Logger
}

func (c Charon) Run(ctx context.Context) {
	if _, err := os.Stat(c.Path); err != nil {
		c.Logger.WarnContext(ctx, "charon is not installed, IPsec tunnels are unavailable", slog.String("path", c.Path))
		return
	}

	backoff := charonMinBackoff

	for ctx.Err() == nil {
		if c.answering(ctx) {
			c.Logger.InfoContext(ctx, "using the charon already running", slog.String("socket", c.Socket))

			if !sleep(ctx, charonMaxBackoff) {
				return
			}

			continue
		}

		started := time.Now()
		err := c.runOnce(ctx)

		if ctx.Err() != nil {
			return
		}

		if time.Since(started) > charonStable {
			backoff = charonMinBackoff
		}

		c.Logger.WarnContext(ctx, "charon exited, restarting it", slog.Any("error", err), slog.Duration("after", backoff))

		if !sleep(ctx, backoff) {
			return
		}

		backoff = min(backoff*2, charonMaxBackoff)
	}
}

func (c Charon) answering(ctx context.Context) bool {
	var d net.Dialer

	conn, err := d.DialContext(ctx, "unix", c.Socket)
	if err != nil {
		return false
	}

	_ = conn.Close()

	return true
}

func (c Charon) runOnce(ctx context.Context) error {
	conf, err := WriteCharonConfig(c.Socket)
	if err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, c.Path) // #nosec G204

	cmd.Env = append(os.Environ(), "STRONGSWAN_CONF="+conf)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = charonStopGrace

	out, err := cmd.StderrPipe()
	if err != nil {
		return err
	}

	cmd.Stdout = cmd.Stderr

	if err := cmd.Start(); err != nil {
		return err
	}

	last := c.log(ctx, out)

	if err := cmd.Wait(); err != nil {
		if len(last) > 0 {
			return fmt.Errorf("%w: %s", err, strings.Join(last, " | "))
		}

		return err
	}

	return nil
}

func WriteCharonConfig(socket string) (string, error) {
	dir := filepath.Dir(socket)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}

	var b strings.Builder
	if err := strongswanConfTemplate.Execute(&b, struct{ Socket string }{socket}); err != nil {
		return "", err
	}

	path := filepath.Join(dir, "strongswan.conf")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		return "", err
	}

	return path, nil
}

func (c Charon) log(ctx context.Context, out io.Reader) []string {
	scanner := bufio.NewScanner(out)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var last []string

	for scanner.Scan() {
		line := scanner.Text()
		c.Logger.DebugContext(ctx, line, slog.String("component", "charon"))
		last = append(last, line)

		if len(last) > charonLastLines {
			last = last[1:]
		}
	}

	return last
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()

	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}
