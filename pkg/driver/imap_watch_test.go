package driver

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func TestIMAPIdleUsesDedicatedTimeoutAndCancelsPromptly(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	idleStarted := make(chan struct{})
	serverErr := make(chan error, 1)
	t.Cleanup(func() { _ = listener.Close() })
	go func() { serverErr <- serveIdleIMAP(listener, idleStarted) }()

	address := listener.Addr().(*net.TCPAddr)
	drv := &imapDriver{
		host:            address.IP.String(),
		port:            address.Port,
		username:        "user@example.com",
		password:        "secret",
		mailbox:         "INBOX",
		authMethod:      "password",
		dialTimeout:     500 * time.Millisecond,
		activityTimeout: 80 * time.Millisecond,
	}
	drv.connectFunc = drv.connect

	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		result <- drv.idleOnce(ctx, "INBOX", make(chan WatchEvent, 1))
	}()

	select {
	case <-idleStarted:
	case err := <-serverErr:
		t.Fatalf("server stopped before IDLE: %v", err)
	case <-time.After(time.Second):
		t.Fatal("client did not enter IDLE")
	}

	// Ordinary commands use an 80 ms inactivity timeout in this test. IDLE must
	// remain alive for longer because it has its own periodically restarted
	// activity budget.
	time.Sleep(200 * time.Millisecond)
	select {
	case err := <-result:
		t.Fatalf("IDLE inherited the ordinary command timeout: %v", err)
	default:
	}

	cancel()
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("cancel IDLE: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("IDLE cancellation did not terminate the connection promptly")
	}
}

func serveIdleIMAP(listener net.Listener, idleStarted chan<- struct{}) error {
	conn, err := listener.Accept()
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := fmt.Fprint(conn, "* OK MailSplice IDLE test ready\r\n"); err != nil {
		return err
	}

	scanner := bufio.NewScanner(conn)
	idleTag := ""
	for scanner.Scan() {
		line := scanner.Text()
		if idleTag != "" && strings.EqualFold(strings.TrimSpace(line), "DONE") {
			if _, err := fmt.Fprintf(conn, "%s OK IDLE completed\r\n", idleTag); err != nil {
				return err
			}
			idleTag = ""
			continue
		}

		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		tag := fields[0]
		switch strings.ToUpper(fields[1]) {
		case "CAPABILITY":
			_, err = fmt.Fprintf(conn, "* CAPABILITY IMAP4rev1 IDLE\r\n%s OK CAPABILITY completed\r\n", tag)
		case "LOGIN":
			_, err = fmt.Fprintf(conn, "%s OK LOGIN completed\r\n", tag)
		case "EXAMINE", "SELECT":
			_, err = fmt.Fprintf(conn, "* FLAGS (\\Seen)\r\n* 0 EXISTS\r\n* 0 RECENT\r\n%s OK [READ-ONLY] mailbox selected\r\n", tag)
		case "IDLE":
			idleTag = tag
			close(idleStarted)
			_, err = fmt.Fprint(conn, "+ idling\r\n")
		case "LOGOUT":
			_, err = fmt.Fprintf(conn, "* BYE logging out\r\n%s OK LOGOUT completed\r\n", tag)
		default:
			_, err = fmt.Fprintf(conn, "%s BAD unsupported test command\r\n", tag)
		}
		if err != nil {
			return err
		}
	}
	return scanner.Err()
}
