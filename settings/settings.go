// Package settings reads settings.ini, the only place the app's settings are kept.
package settings

import (
	"errors"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
)

// Settings are the values in the file. Method is the name of its one section. Over SMB, Folder starts with the share's name.
type Settings struct {
	Method, Address, Port, User, Password, Folder, CardFolder string
}

// ErrNotSetUp is a file whose address is still empty, as Template leaves it.
var ErrNotSetUp = errors.New("Not set up yet.")

// Card is the Q2's card. The app's folder is .q2/apps/musicsync on it, or .musicsync before Q2 Pod 2.0.6.
const Card = "/mnt/mmc"

// OnCard is a file's path as a computer shows the card.
func OnCard(file string) string { return strings.TrimPrefix(file, Card+"/") }

// Template is the file a first run writes.
const Template = `ADDRESS =
CARD_FOLDER = Music Sync

[webdav]
PORT = 8080
USER = q2
PASSWORD =
FOLDER =

; ADDRESS is the computer's, such as 192.168.1.20
; FOLDER is a folder inside what it shares. Leave it empty for all of it.
; Anyone with the card can read PASSWORD, so use one that is used for nothing else.
;
; To use SMB or SFTP, replace the [webdav] section with one of these:
;
; [smb]
; SHARE =
; USER =
; PASSWORD =
; FOLDER =
;
; [sftp]
; PORT = 22
; USER = q2
; PASSWORD =
; FOLDER =
`

var usualPort = map[string]string{"smb": "445", "webdav": "8080", "sftp": "22"}

// Read reads a settings file. Errors are shown on the Q2 as they are.
func Read(file string) (Settings, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return Settings{}, fmt.Errorf("Can't read %s on the card.", OnCard(file))
	}
	// what each section may hold; "" is the part above the first one
	login := func() map[string]string {
		return map[string]string{"port": "", "user": "", "password": "", "folder": ""}
	}
	all := map[string]map[string]string{"webdav": login(), "smb": login(), "sftp": login(),
		"": {"address": "", "card_folder": "Music Sync"}}
	all["smb"]["share"] = ""

	section := ""
	for i, line := range strings.Split(strings.TrimPrefix(string(data), "\xef\xbb\xbf"), "\n") {
		bad := func(why string) (Settings, error) {
			return Settings{}, fmt.Errorf("settings.ini, line %d: %s", i+1, why)
		}
		line = strings.TrimSpace(line)
		if line == "" || line[0] == ';' || line[0] == '#' {
			continue
		}
		if line[0] == '[' {
			before := section
			section = strings.ToLower(strings.TrimSpace(strings.Trim(line, "[]")))
			switch {
			case usualPort[section] == "":
				return bad("the section must be [webdav], [smb] or [sftp].")
			case before == section:
				return bad("[" + section + "] is there twice. Remove one.")
			case before != "":
				return bad("only one method can be used. Remove [" + before + "] or [" + section + "].")
			}
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key, value = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)
		if !ok {
			return bad("there is no = on this line.")
		}
		if _, known := all[section][key]; !known {
			if section == "" {
				return bad(strings.ToUpper(key) + " doesn't belong above the sections.")
			}
			return bad(strings.ToUpper(key) + " doesn't belong under [" + section + "].")
		}
		switch n, err := strconv.Atoi(value); {
		case key == "port" && value != "" && (err != nil || n < 1 || n > 65535):
			return bad("PORT must be a number from 1 to 65535.")
		case key == "card_folder" && (value == "" || path.Clean("/"+value) != "/"+value || value[0] == '.'):
			return bad("CARD_FOLDER must be a folder name, such as Music Sync.")
		}
		all[section][key] = value
	}

	top := all[""]
	s := Settings{Method: section, Address: top["address"], CardFolder: top["card_folder"]}
	switch {
	case s.Address == "":
		return s, fmt.Errorf("%w Edit %s on the card.", ErrNotSetUp, OnCard(file))
	case s.Method == "":
		return s, fmt.Errorf("settings.ini: a section is missing: [webdav], [smb] or [sftp].")
	}
	used := all[s.Method]
	s.Port, s.User, s.Password, s.Folder = used["port"], used["user"], used["password"], used["folder"]
	if s.Port == "" {
		s.Port = usualPort[s.Method]
	}
	if s.Method == "smb" {
		share := strings.Trim(used["share"], `/\`)
		if share == "" {
			return s, fmt.Errorf("settings.ini: SHARE is missing under [smb].")
		}
		s.Folder = strings.TrimSuffix(share+"/"+strings.Trim(strings.ReplaceAll(s.Folder, `\`, "/"), "/"), "/")
	}
	return s, nil
}
