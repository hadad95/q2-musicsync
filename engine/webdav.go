//go:build musicsync_webdav || (!musicsync_sftp && !musicsync_smb)

package main

import _ "github.com/rclone/rclone/backend/webdav"
