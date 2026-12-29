package bridge

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

// SMTP uses implicit TLS. Only an operator-owned sender appears in headers.
type SMTP struct{ Address, Username, Password, From string }

func (s SMTP) Validate() error {
	if _, _, e := net.SplitHostPort(s.Address); e != nil {
		return e
	}
	a, e := mail.ParseAddress(s.From)
	if e != nil || a.Address != s.From {
		return fmt.Errorf("invalid BROKA_SMTP_FROM")
	}
	if s.Username == "" || s.Password == "" {
		return fmt.Errorf("missing SMTP credentials")
	}
	return nil
}
func (s SMTP) Send(ctx context.Context, to, link string) error {
	if strings.Contains(link, "/verify#") {
		return s.message(ctx, to, "Confirm your Broka email", "Verify your email within 30 minutes.\r\n"+link+"\r\n")
	}
	return s.message(ctx, to, "Broka account recovery", "برای تغییر گذرواژهٔ بروکا تا ۱۵ دقیقه از این پیوند استفاده کنید. اگر درخواستی نداده‌اید، این پیام را نادیده بگیرید.\r\n\r\nReset your Broka password within 15 minutes. Ignore this email if you did not request it.\r\n\r\n"+link+"\r\n")
}
func (s SMTP) Digest(ctx context.Context, to, body string) error {
	return s.message(ctx, to, "Broka weekly highlights", body)
}
func (s SMTP) message(ctx context.Context, to, subject, body string) error {
	host, _, err := net.SplitHostPort(s.Address)
	if err != nil {
		return err
	}
	d := tls.Dialer{Config: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}}
	conn, err := d.DialContext(ctx, "tcp", s.Address)
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer c.Close()
	if err = c.Auth(smtp.PlainAuth("", s.Username, s.Password, host)); err != nil {
		return err
	}
	if err = c.Mail(s.From); err != nil {
		return err
	}
	if err = c.Rcpt(to); err != nil {
		return err
	}
	out, err := c.Data()
	if err != nil {
		return err
	}
	if _, err = fmt.Fprintf(out, "From: Broka <%s>\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s", s.From, subject, body); err != nil {
		return err
	}
	if err = out.Close(); err != nil {
		return err
	}
	return c.Quit()
}
