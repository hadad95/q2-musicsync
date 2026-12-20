# Music Sync

A card app for [Q2 Pod](https://github.com/DiamondBond/q2-pod) on the Shanling Q2. Press **Sync now** and a folder on the
card becomes an exact copy of your music folder, over Wi-Fi.

- **One way.** Your music folder is only ever read. The card is changed to match it.
- **Only what changed.** After the first sync, only new and changed songs are copied, and songs you removed are removed.
- **Your choice of server.** It reads from WebDAV, SMB (Windows and NAS shares) or SFTP. There is nothing of ours to
  install on the computer.
- **Light.** The Q2 has 128 MB of memory. In tests the part that copies used 23 MB at most, only while syncing, and
  music kept playing.

The copying is done by [rclone](https://rclone.org), built into the app as a library. You don't need rclone on your
computer, though it's an easy way to share a folder if you have no server yet.

## Install

1. On the Q2, install **Music Sync** from **Library → App Store**.
2. Open **Library → Apps → Music Sync** once. It writes `settings.ini` in its [folder on the card](#settings).
3. [Share your music folder](#share-your-music), if it isn't shared already.
4. Connect the Q2 by USB, or put the card in a reader, and [fill in `settings.ini`](#settings).

The App Store updates it too, and your settings stay as they are. **Remove** deletes the settings, but not your music.

To install it without the App Store, download `musicsync.zip` from the
[latest release](https://github.com/hadad95/q2-musicsync/releases/latest) and unzip it to the top of the card. To update,
copy what's in the new `.musicsync` folder over what's in the old one. If the card has `.q2/apps/musicsync`, that's the
old one: Q2 Pod ignores a new `.musicsync` folder beside it.

The other zips there, such as `webdav-only-musicsync.zip`, hold a single method each and use a little less memory. If
you're not sure, take `musicsync.zip`, which has all three and is the App Store's.

## Share your music

Your music folder has to be on one of these, on your home network:

- **A WebDAV server**, over `http://`. `https://` isn't supported.
- **An SFTP server** that takes a password. Keys aren't supported.
- **An SMB share**, such as Windows or Mac file sharing, or a NAS.

Any will do. Give the Q2 a login that may only read, if you can, with a password you use for nothing else.

If you have none yet, [rclone](https://rclone.org/downloads/) can be the server, on Windows, macOS and Linux. **Run only
one of these two commands.** If you're not sure which, take WebDAV.

**WebDAV**, the fastest in our tests:

```sh
rclone serve webdav "MUSIC FOLDER" --addr :8080 --user q2 --pass PASSWORD --read-only --dir-cache-time 0s
```

**Or SFTP**, which is encrypted:

```sh
rclone serve sftp "MUSIC FOLDER" --addr :2022 --user q2 --pass PASSWORD --read-only --dir-cache-time 0s
```

Keep `--dir-cache-time 0s`. Without it rclone remembers its list of files for 5 minutes, and a sync misses what you
changed meanwhile.

## Settings

The app's folder on the card is `.q2/apps/musicsync`, or `.musicsync` before Q2 Pod 2.0.6, which moves it there. Both are
hidden. `settings.ini` in it has the computer's address, the folder on the card, and one section for the server you use.

WebDAV, matching the rclone command above:

```ini
ADDRESS = 192.168.1.20
CARD_FOLDER = Music Sync

[webdav]
PORT = 8080
USER = q2
PASSWORD = PASSWORD
FOLDER =
```

SMB, for the folder `Albums` in a share called `Music`:

```ini
[smb]
SHARE = Music
USER = me
PASSWORD = PASSWORD
FOLDER = Albums
```

SFTP, matching the rclone command above:

```ini
[sftp]
PORT = 2022
USER = q2
PASSWORD = PASSWORD
FOLDER =
```

Other SFTP servers usually use port 22, and may need the full path in `FOLDER`, such as `/home/me/Music`.

| Setting | |
|---|---|
| `ADDRESS` | The computer's address on your network. Most routers can be set to keep it the same. |
| `CARD_FOLDER` | The folder on the card that becomes the copy. `Music Sync` unless you change it. |
| `PORT` | Leave it out for the usual one: WebDAV 8080, SMB 445, SFTP 22 |
| `SHARE` | SMB only: the share's name |
| `FOLDER` | A folder inside what the server shares. Leave it empty for all of it. |

There can be only one section. If something is wrong, the app names the line.

**The password is stored as plain text**, so anyone with the card can read it.

## Use

| Row | |
|---|---|
| **Sync now** | Compares both sides, then copies and removes. You can leave the page, and press it again to see the progress. |
| **Check for changes** | Shows what a sync would do, and changes nothing |
| **Last sync** | When it was, and what it did |
| **Settings (read-only)** | What `settings.ini` says |

While it works, two arrows in a circle show in the status bar. A sync keeps running while you use the Q2. Connecting USB storage stops it, and the next one carries on.

The app doesn't update the Q2's library. After a sync that changed something, do that yourself with **Library → Update
Library → Scan music now**.

If you have a lot of music, copy it into the card folder by USB or with a card reader first, then use the app to sync
changes. The first sync then only compares, if the files kept their dates.

## What keeps your music safe

- Nothing outside the card folder is touched.
- If the music folder is empty or can't be found, nothing is changed.
- It asks before the first sync into a folder that already holds files, and before removing more than 20 files that are
  also more than 10% of the folder.
- It checks for free space before copying.
- Songs are removed last, and only if every copy worked.
- An interrupted copy never replaces a good song.

Copies are checked by size, not by checksum. Songs are compared by size and date.

## Limits

- It syncs when you press the button, never by itself.
- One server and one folder.
- Hidden files and folders, `Thumbs.db` and `desktop.ini` are skipped. Empty folders aren't copied.
- Over SFTP, it doesn't check that it's the same server as last time.

## If something goes wrong

The app says what happened and what to do. Details of the last check or sync are in `sync.log`, in the
[app's folder](#settings). It never holds your password, but it can hold your server's address and the names of songs,
so look through it before you share it.

## Build

Needs [Go](https://go.dev/dl/) 1.27.5 or later, and `zip`.

The normal build includes all three methods. If you only use one, you can save memory and card space by adding
`-tags=musicsync_webdav`, `-tags=musicsync_smb` or `-tags=musicsync_sftp` to both `go build` and `go list` below.
To switch to another method later, install a build that includes it.

On Linux, or in WSL:

```sh
mkdir -p out/.musicsync
for p in app:q2-musicsync engine:engine; do
    f=out/.musicsync/${p#*:}
    CGO_ENABLED=0 GOOS=linux GOARCH=mipsle GOMIPS=softfloat \
        go build -trimpath -ldflags='-s -w -buildid=' -o "$f" "./${p%:*}"
    # the Q2 only runs programs marked nan2008, which Go doesn't do
    printf '\024' | dd of="$f" bs=1 seek=37 conv=notrunc
done
cp app/run app/q2app app/bar.png app/pane.png out/.musicsync/
# the licences of everything that is built in
{
    cat LICENSE "$(go env GOROOT)/LICENSE"
    GOOS=linux GOARCH=mipsle go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' ./app ./engine |
        sort -u | while read -r name dir; do
            printf '\n===== https://%s\n\n' "$name"
            find "$dir" -maxdepth 1 \( -name 'LICENSE*' -o -name 'COPYING*' -o -name 'NOTICE*' \) -exec cat {} +
        done
} > out/.musicsync/licences.txt
(cd out && zip -r musicsync.zip .musicsync)
```

`go test ./...` runs the tests.

| Folder | |
|---|---|
| `app` | The pages on the Q2. Runs while they're open or a sync runs. |
| `engine` | rclone as a library. Runs only during a check or a sync. |
| `settings` | Reads `settings.ini`, for both |

The reasons behind it all, and the measurements, are in [PLAN.md](PLAN.md).

## Licence

MIT: see [LICENSE](LICENSE). The licences of everything built in are in `licences.txt` in the zip.

## Thanks

To [rclone](https://github.com/rclone/rclone) (MIT licence), which does the hard part, and to
[Q2 Pod](https://github.com/DiamondBond/q2-pod).
