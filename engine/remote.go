package main

import (
	"path"
	"strings"

	"github.com/rclone/rclone/fs/config/obscure"

	"musicsync/settings"
)

// remote is the source as rclone names it. Each value is quoted, so none can add an option.
func remote(s settings.Settings) string {
	q := func(v string) string { return `"` + strings.ReplaceAll(v, `"`, `""`) + `"` }
	login := ",user=" + q(s.User)
	if s.Password != "" {
		login += ",pass=" + q(obscure.MustObscure(s.Password))
	}
	switch s.Method {
	case "webdav":
		return ":webdav,vendor=rclone,url=" + q("http://"+s.Address+":"+s.Port) + login + ":" + s.Folder
	case "sftp":
		// Keep four 32 KiB reads in flight. aes128-ctr costs the Q2's processor about half of what the default does.
		return ":sftp,shell_type=none,disable_hashcheck=true,concurrency=4,ciphers=" + q("aes128-ctr aes256-ctr aes128-gcm@openssh.com chacha20-poly1305@openssh.com") +
			",host=" + q(s.Address) + ",port=" + s.Port + login + ":" + s.Folder
	}
	return ":smb,host=" + q(s.Address) + ",port=" + s.Port + login + ":" + strings.Trim(s.Folder, "/")
}

// card is the destination. FAT can't hold some characters and ignores letter case.
func card(s settings.Settings, root string) string {
	return `:local,case_insensitive=true,encoding="Slash,LtGt,DoubleQuote,Colon,Question,Asterisk,Pipe,BackSlash,Ctl,RightSpace,RightPeriod,InvalidUtf8,Dot":` +
		path.Join(root, s.CardFolder)
}
