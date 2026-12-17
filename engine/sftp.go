//go:build musicsync_sftp || (!musicsync_smb && !musicsync_webdav)

package main

import _ "github.com/rclone/rclone/backend/sftp"
