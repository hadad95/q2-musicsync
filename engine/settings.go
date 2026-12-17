package main

import (
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/rclone/rclone/fs/config/obscure"
)

// settings is settings.ini: the only place the app's settings are kept.
type settings struct {
	method, address, port, user, password, folder, cardFolder string
}

var usualPort = map[string]string{"smb": "445", "webdav": "8080", "sftp": "22"}

// readSettings reads a settings file. Errors are shown on the Q2 as they are.
func readSettings(file string) (settings, error) {
	s := settings{cardFolder: "Music Sync"}
	data, err := os.ReadFile(file)
	if err != nil {
		return s, fmt.Errorf("Can't read %s.", file)
	}
	keys := map[string]*string{"method": &s.method, "address": &s.address, "port": &s.port, "user": &s.user,
		"password": &s.password, "folder": &s.folder, "card_folder": &s.cardFolder}
	for i, line := range strings.Split(strings.TrimPrefix(string(data), "\xef\xbb\xbf"), "\n") {
		bad := func(why string) error { return fmt.Errorf("settings.ini, line %d: %s", i+1, why) }
		line = strings.TrimSpace(line)
		if line == "" || line[0] == ';' || line[0] == '#' {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key, value = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)
		to := keys[key]
		if !ok {
			return s, bad("there is no = on this line.")
		}
		if to == nil {
			return s, bad("there is no setting called " + key + ".")
		}
		switch n, err := strconv.Atoi(value); {
		case key == "method" && usualPort[strings.ToLower(value)] == "":
			return s, bad("the method must be smb, webdav or sftp.")
		case key == "port" && value != "" && (err != nil || n < 1 || n > 65535):
			return s, bad("the port must be a number from 1 to 65535.")
		case key == "card_folder" && (value == "" || path.Clean("/"+value) != "/"+value || value[0] == '.'):
			return s, bad("the card folder must be a folder name, such as Music Sync.")
		}
		*to = value
	}
	s.method = strings.ToLower(s.method)
	switch {
	case s.method == "":
		return s, fmt.Errorf("settings.ini: the method is missing.")
	case s.address == "":
		return s, fmt.Errorf("settings.ini: the address is missing.")
	case s.method == "smb" && strings.Trim(s.folder, "/") == "":
		return s, fmt.Errorf("settings.ini: the folder is missing. SMB needs the share's name.")
	}
	if s.port == "" {
		s.port = usualPort[s.method]
	}
	return s, nil
}

// remote is the source as rclone names it. Each value is quoted, so none can add an option.
func (s settings) remote() string {
	q := func(v string) string { return `"` + strings.ReplaceAll(v, `"`, `""`) + `"` }
	login := ",user=" + q(s.user)
	if s.password != "" {
		login += ",pass=" + q(obscure.MustObscure(s.password))
	}
	switch s.method {
	case "webdav":
		return ":webdav,vendor=rclone,url=" + q("http://"+s.address+":"+s.port) + login + ":" + s.folder
	case "sftp":
		// aes128-ctr costs the Q2's processor about half of what the default does
		return ":sftp,shell_type=none,disable_hashcheck=true,ciphers=" + q("aes128-ctr aes256-ctr aes128-gcm@openssh.com chacha20-poly1305@openssh.com") +
			",host=" + q(s.address) + ",port=" + s.port + login + ":" + s.folder
	}
	return ":smb,host=" + q(s.address) + ",port=" + s.port + login + ":" + strings.Trim(s.folder, "/")
}

// card is the destination. FAT can't hold some characters and ignores letter case.
func (s settings) card(root string) string {
	return `:local,case_insensitive=true,encoding="Slash,LtGt,DoubleQuote,Colon,Question,Asterisk,Pipe,BackSlash,Ctl,RightSpace,RightPeriod,InvalidUtf8,Dot":` +
		path.Join(root, s.cardFolder)
}
