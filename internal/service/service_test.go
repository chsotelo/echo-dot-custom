package service

import (
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

func TestFiles(t *testing.T) {
	u := Unit{Exe: "/home/a b/butaca", Config: "/c/100%.json", Path: "/bin:/x&y", Log: "/l"}
	path, s := u.File("linux", "/home/a")
	if path != "/home/a/.config/systemd/user/butaca.service" || !strings.Contains(s, `ExecStart="/home/a b/butaca" serve -config "/c/100%%.json"`) || !strings.Contains(s, `Environment="PATH=/bin:/x&y"`) {
		t.Errorf("linux: %s\n%s", path, s)
	}
	_, s = u.File("darwin", "/Users/a")
	d := xml.NewDecoder(strings.NewReader(s))
	for {
		if _, err := d.Token(); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("darwin: %v\n%s", err, s)
		}
	}
	if c := u.commands("windows", "", true); len(c) != 2 || c[0][len(c[0])-1] != `"/home/a b/butaca" serve -config "/c/100%.json"` {
		t.Errorf("windows: %q", c)
	}
}
