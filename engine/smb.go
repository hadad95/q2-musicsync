//go:build musicsync_smb || (!musicsync_sftp && !musicsync_webdav)

package main

import _ "github.com/rclone/rclone/backend/smb"
