package main

import (
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// Q2SPOT/1 is how Q2 Pod asks an app for a page: one request and one reply per connection
// (q2-pod's docs/librespot.md).
const protocol = "Q2SPOT/1\n"

// A row's fields, in the order they are sent.
type row struct{ kind, uri, title, subtitle, context, position string }

var escape = strings.NewReplacer("%", "%25", "\t", "%09", "\n", "%0A", "\r", "%0D", "\x00", "")

func cut(s string, n int) string {
	if len(s) > n {
		s = strings.ToValidUTF8(s[:n], "")
	}
	return s
}

func serve(path string, answer func(op, arg string) (string, []row)) error {
	_ = os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		go func() {
			defer c.Close()
			_ = c.SetDeadline(time.Now().Add(15 * time.Second))
			data, _ := io.ReadAll(io.LimitReader(c, 8<<10))
			_, _ = io.WriteString(c, reply(string(data), answer))
		}()
	}
}

func reply(request string, answer func(op, arg string) (string, []row)) string {
	line, ok := strings.CutPrefix(request, protocol)
	f := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
	if _, err := strconv.Atoi(f[0]); !ok || err != nil || len(f) < 2 {
		return protocol + "0\tbad\tBad request\t\n"
	}
	arg := ""
	if len(f) > 2 {
		arg = f[2] // this app's own arguments never hold a character that is escaped
	}
	message, rows := answer(f[1], arg)
	out := protocol + f[0] + "\tok\t" + escape.Replace(cut(message, 120)) + "\t\n"
	for _, r := range rows {
		out += strings.Join([]string{r.kind, r.uri, escape.Replace(cut(r.title, 255)),
			escape.Replace(cut(r.subtitle, 255)), r.context, r.position}, "\t") + "\n"
	}
	return out
}
