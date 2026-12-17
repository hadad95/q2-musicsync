package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func read(t *testing.T, text string) (Settings, error) {
	file := filepath.Join(t.TempDir(), "settings.ini")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return Read(file)
}

func TestRead(t *testing.T) {
	if _, err := read(t, Template); err != ErrNotSetUp {
		t.Errorf("template: %v", err)
	}
	const top = "\xef\xbb\xbfaddress = 10.0.0.2\r\n"
	for text, want := range map[string]Settings{
		"[webdav]\r\nuser = dav\r\npassword = a=b;c\r\n":                   {"webdav", "10.0.0.2", "8080", "dav", "a=b;c", "", "Music Sync"},
		"[SMB]\r\nshare = Q2Test\r\nuser = win\r\nfolder = \\Rock\\Live\\": {"smb", "10.0.0.2", "445", "win", "", "Q2Test/Rock/Live", "Music Sync"},
		"[sftp]\r\nport = 2022\r\nuser = ssh\r\nfolder = /music":           {"sftp", "10.0.0.2", "2022", "ssh", "", "/music", "Music Sync"},
	} {
		if got, err := read(t, top+text); err != nil || got != want {
			t.Errorf("%q: %+v, %v", text, got, err)
		}
	}
	for _, method := range []string{"smb", "sftp"} { // the template's examples, their ; removed
		_, example, _ := strings.Cut(Template, "\n;["+method+"]\n")
		example, _, _ = strings.Cut(example, "\n\n")
		example = "\n" + strings.Replace(example, ";share    =", ";share = x", 1)
		got, err := read(t, top+"["+method+"]"+strings.ReplaceAll(example, "\n;", "\n"))
		if err != nil || got.Method != method || got.Port != usualPort[method] {
			t.Errorf("template's %s: %+v, %v", method, got, err)
		}
	}
}

func TestMistakes(t *testing.T) {
	for text, want := range map[string]string{
		"method = smb":              "line 1: method doesn't belong above the sections.",
		"[webdav]\nuser = a\n[smb]": "line 3: only one method can be used. Remove [webdav] or [smb].",
		"[smb]\n[smb]":              "line 2: [smb] is there twice.",
		"user = q2":                 "line 1: user doesn't belong above the sections.",
		"[webdav]\nshare = x":       "line 2: share doesn't belong under [webdav].",
		"[ftp]":                     "line 1: the section must be",
		"\n[sftp]\nport = 99999":    "line 3: the port must be",
		"card_folder = ../Music":    "line 1: the card folder must be",
		"hello":                     "line 1: there is no =",
		"address = 1\n[smb]":        "the share is missing under [smb].",
		"address = 1":               "a section is missing",
	} {
		if _, err := read(t, text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", text, err)
		}
	}
}
