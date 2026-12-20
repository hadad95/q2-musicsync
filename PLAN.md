# Music Sync: a card app for Q2 Pod

Press **Sync now** on the Q2 and its card gets an exact copy of your music folder, over Wi-Fi. It uses [rclone](https://rclone.org) (MIT licence) for the copying.

Repo `q2-musicsync`, app id `musicsync`, card folder `.musicsync/` (Q2 Pod 2.0.6 moves it to `.q2/apps/musicsync/`), binary `q2-musicsync`, shown on screen as **Music Sync**.

## Goals

1. **One press syncs everything.** No picking files or folders each time.
2. **One way only.** The card is changed to match the source. The source is only ever read.
3. **Least memory, then least CPU.** The Q2 has 128 MB of RAM and no swap, and music may be playing.
4. **Any computer.** Windows, macOS, Linux or a NAS.
5. **Clear on screen.** Every message says what happened and what to do next.

Not in this version: automatic or scheduled sync, syncing while charging, two-way sync, several sources, choosing folders, and any program of our own for the computer.

## Working rules

- Never open a pull request on any repo unless the user asks for one.
- No Claude session link in commit messages.
- Ask before creating a branch, and suggest a name.
- Ask before adding a script, tool or dependency this plan doesn't name.
- Don't change rclone's source.
- Test on a normal Q2 Pod release. Never ask for a dev build: without one there is no remote shell, so tests are started from the app and leave their results on the card.
- Stop at the end of each phase with a short report.

## Connection methods

In order of priority:

| Shown as | On the computer | Encrypted | State |
|---|---|---|---|
| **Network share (SMB)** | Share the music folder with the system's own file sharing. Nothing to install. | If the computer asks for it (SMB3) | Tested with Samba. Not tested with Windows or macOS. |
| **WebDAV** | Any WebDAV server over plain HTTP. For example, install rclone and serve the folder, from `rclone gui` or a command. | No | Tested with rclone's command and with another server. The GUI is not tried yet. |
| **SFTP** | An SSH server or NAS, or rclone serving SFTP. | Yes | Tested with rclone and with OpenSSH |

Any server for these will do. rclone on the computer is only an example, for people without a server:

```sh
rclone serve webdav "/path/to/Music" --addr :8080 --user q2 --pass <password> --read-only --dir-cache-time 0s
```

`--dir-cache-time 0s` matters: without it rclone's server remembers each folder's list for 5 minutes, over WebDAV and SFTP, so a sync soon after a change doesn't see it. The README says so.

`rclone gui` has a **Serves** screen that can start the same server. Its exact steps still have to be tried and written down. The server has to listen on the network, not only on the computer itself, and rclone has to stay running.

The README recommends a read-only login or share for every method, so the computer also refuses changes.

## Design

Two programs, so that almost nothing is in memory until a sync runs:

| Program | Job | Runs | Memory measured on a PC |
|---|---|---|---|
| `q2-musicsync` | The app's page, settings and messages. Go standard library only. | While the page is in use or a sync runs. Ends itself after 5 idle minutes. | 2.4 MB for a bare page server |
| `engine` | rclone as a library: local, SMB, WebDAV, SFTP | Only during a check or a sync | about 19 MB over SMB and WebDAV, 22 MB over SFTP |

The second figure includes about 15 MB of program file, which the system can drop and read again from the card. Private memory is 4.3 to 6.8 MB.

- **Nothing runs at start-up.** The manifest has no `wifi=1`. Pod starts the app from its row.
- **`engine` runs from the card**, never from `/tmp`, which is RAM. It is 21 MB.
- **The engine is started with `oom_score_adj` 1000 and `nice` 10**, so if memory runs out the sync stops, not the player.
- **The password goes to the engine through `settings.ini`**, never on the command line, where other apps could see it.
- **The check and the sync share one engine run and one connection.**

### Settings for low memory and CPU

Measured with the x86 32-bit build, limited to two cores, copying 1,000 files of 1 MB:

| Choice | Why |
|---|---|
| One transfer and one checker at a time | Less buffering |
| No read-ahead buffer (2 MB for SMB), no multi-part downloads | rclone's defaults are 16 MB per transfer and several streams |
| `GOGC=50`, `GOMAXPROCS=1` | Private memory over WebDAV fell from 7.1 to 4.5 MB for the same CPU time |
| Compare by size and date, not checksum | A check reads no music |
| Library, not rclone's command line | 2.6 MB smaller program, about 1.5 MB less memory |
| `aes128-ctr` for SFTP | 5.3 s of CPU against 11.1 s for the default, in the emulated Q2 build |

CPU time to copy 1,000 files of 1 MB: WebDAV 1.2 s, SMB 1.8 s, SFTP about 11 s, SMB with encryption 15 s. Encrypted SMB costs the most, so leave it off unless it is wanted.

SFTP still uses about 8 times the CPU of WebDAV, because it encrypts. On SFTP, `GOGC=50` costs 11.3 s against 9.7 s: less memory for more CPU. On the Q2 it made no clear difference.

## How a sync works

1. Check that Wi-Fi is connected and the settings are complete.
2. Connect, list both sides, and work out what to add, replace and remove. Nothing is changed yet.
3. Run the safety checks below.
4. Copy new and changed files. Each is written under a temporary name and renamed when complete, so an interrupted copy never replaces a good song.
5. Remove files that are gone from the source, only if every copy worked, and only those found in step 2. A source that vanishes meanwhile can't empty the card.
6. The app doesn't touch the Q2's library (decided 17 December 2026). After a sync that changed something, its page suggests Library > Update Library.

While it runs, the app writes `hold=1`, which keeps standby away, and `bar=1`, which shows `bar.png` in the status bar, and clears both at the end. `pane.png` is the same arrows, large, which Q2 Pod shows on Home when the app is the Shortcut. A running app already keeps Smart Wi-Fi on.

### Safety checks

| Situation | What the app does |
|---|---|
| The source is empty or can't be found | Stops. Changes nothing. |
| More than 20 files **and** more than 10% of the synced files would be removed | Asks first |
| The card folder already holds files on the first sync | Asks first |
| Not enough free space on the card | Stops before copying and says how much is needed |
| The connection drops | Once nothing arrives for 5 s, the app tries the server's port for up to 10 s, then stops. If the port answers but nothing arrives for a minute, it stops too. Removes nothing. The next sync carries on from there, starting the unfinished song again. |

The first check matters. When the source folder is missing, rclone's server reports it as empty, and in tests rclone then started deleting from the card. Its own limit, `--max-delete 20`, still deleted 20 files before stopping.

SMB and OpenSSH report a missing folder as an error, so only rclone's server has this trap. The check covers all of them.

Only the sync folder on the card, `Music Sync` unless changed, is ever touched.

Skipped on both sides: `.DS_Store`, `._*`, `Thumbs.db`, `desktop.ini` and hidden folders. Everything else is copied, covers and lyrics included.

## Where settings are kept: the two options

| | On the Q2 | `settings.ini` on the card |
|---|---|---|
| **How** | Rows on a Settings page, typed in Pod's T9 box | Edited in a text editor over USB, in a card reader, or with the File Browser app |
| **Good for** | Small changes, such as a new address. No cable needed. | First setup. Long folder names and passwords can be pasted. |
| **Weak points** | Typing with T9 is slow. Pod refuses a text of 64 bytes or more. | Easy to mistype a name. While USB storage is on, the app is closed. |
| **Mistakes** | Checked as they are entered | Found when the app reads the file. It has to name the line. |
| **Password** | Shown as `***` | Readable by anyone with the card |
| **Cost** | More code: a page for each value, and saving safely | Little code |
| **Memory** | No real difference | No real difference |

Both end up in a file on the card, so the password is stored there either way. FAT and exFAT can't protect it. The README says to use a password that is used for nothing else.

**Decided: the file only, for now.** `settings.ini` is the only place settings are stored, and it is enough to use the app. The Settings page shows what it says. Changing settings on the Q2 comes in a later update (*Later, not now*), and will edit the same file.

```ini
ADDRESS =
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
```

The section says which method is used, and there can be only one. A second is an error that names its line. Keys are written in capitals, but any case is read. A first run writes this file if it isn't there. Windows line endings and a byte order mark are accepted, as Notepad may add them.

## Screens

All drawn by Pod, so they follow the theme. One word for each thing, everywhere: **Sync**, **Check**, **songs to add**, **songs to remove**. The app counts audio files as songs and everything else as other files.

**Music Sync**, the first page. Its rows never change places, only their second lines do.
| Row | Second line |
|---|---|
| Sync now | `From 192.168.1.20 by WebDAV`. During a sync `34 of 120 songs`, and before a large removal `Waiting for your answer`. |
| Check for changes | `Shows what a sync would do` |
| Last sync | `17 Dec, 16:25: 12 added, 3 removed`, or why it stopped |
| Settings (read-only) | `WebDAV, 192.168.1.20` |

**Sync now** and **Check for changes** each open a page that follows the work to its end. Leaving it doesn't stop the sync, and pressing Sync now again comes back to it. Meanwhile Check for changes only says `A sync is running`, and during a check Sync now says `A check is running`.

| Stage | Rows |
|---|---|
| Starting | `Connecting`, then `Checking for changes`, and **Stop** |
| Asking | `Remove 240 songs?` with `They are no longer in your music folder.`, then **Remove and sync** and **Cancel** |
| Copying | A progress bar `34 of 120 songs`, `1.2 GB left`; **Now copying** with the file's name; **Stop sync** |
| Finished | `Sync finished`, `12 added, 3 removed.`, and `Update your library` if the sync changed something |
| Stopped | `Sync stopped` with the reason, and **Sync again** |
| After a check | `12 songs to add`, `1 song to replace`, `3 songs to remove`, then **Sync now**. With nothing to do, `Your card is up to date`. |

Q2 Pod asks for an open page again every 2 s. So that only a press starts a sync, the rows carry a number that is used once. An action may not be called `stop`: Pod takes that as the app closing.

### Messages

A message says what is wrong, then what to do. No codes, no "something went wrong", no rclone wording.

| Cause | Text |
|---|---|
| No settings yet | `Not set up yet. Edit .q2/apps/musicsync/settings.ini on the card.` |
| A bad line in the file | `settings.ini, line 5: PORT must be a number from 1 to 65535.` |
| No Wi-Fi | `Wi-Fi is off. Turn it on and try again.` |
| No answer | `192.168.1.20 doesn't answer. Check that the computer is on and sharing.` |
| Wrong login | `The user name or password is wrong. Check them in settings.ini.` |
| Source empty or missing | `The music folder is empty or missing on the computer. Nothing was changed.` |
| Card full | `The card needs 2.1 GB more free space. Nothing was changed.` |
| Connection lost | `Connection lost after 34 of 120 songs. Sync again to continue.` |

Details for bug reports go in `sync.log` in the app's folder, which is replaced at each sync. It never holds the password.

### FAT cards

Found on a FAT32 image, and handled in the engine:

| Problem | What happened | Setting used |
|---|---|---|
| The clock moves by an hour | Every song was copied again | Dates up to 1 hour and 2 seconds apart count as equal |
| A folder is renamed only in letter case | Its songs were missing from the card until the next sync | Treat the card as ignoring case, and correct the name on the card. Nothing is downloaded again. |
| Two names differ only in letter case | Copied again at every sync | The same setting. One of the two is kept. |
| Names with `? : * "` and a few others | Failed to copy | Stored with a similar wide character |

The cost of the first one: a song changed within an hour of the old version's date, with exactly the same size, is not noticed.

## Measured on a Q2

17 December 2026, on an exFAT card, with the servers on Windows:

| | Result |
|---|---|
| Card alone | writes 10.6 MB/s |
| Wi-Fi alone | 2.4 MB/s, between 1.9 and 3.3 within one run. This is what limits a sync. |
| WebDAV | 1.7 and 3.2 MB/s in two runs |
| SFTP | 1.8 MB/s, and 2.2 with `GOGC=100` |
| SMB | 1.1 and 1.9 MB/s in two runs, and 2.2 with a 2 MB read-ahead |
| Memory | at least 75 MB stayed available, with music playing too. The engine's peak was 23 MB. |
| Processor | 12 to 37% busy |
| Music | no stutter over SMB and SFTP |
| Names | Japanese, Korean, Arabic, Russian, Greek, Thai, accents and emoji are kept |
| Dates | the same after a restart: nothing is copied again |

So `GOGC` stays 50 everywhere, as Wi-Fi sets the speed. SMB alone gets a 2 MB read-ahead: it waits for the computer after each piece. It costs about 3 MB, and its gain is within what Wi-Fi varies by.

## Test results on a PC


- 2,000 files synced exactly. 20,000 small files over SFTP peaked at 23 MB.
- Adding, changing, deleting and renaming gave an exact copy. Files outside the sync folder were untouched.
- A sync killed while replacing a file left the old file intact. The next run cleaned up.
- A server that vanished mid-sync caused no deletions.
- Names FAT doesn't allow, such as `Who?.flac`, were stored with similar characters and not copied again.
- With a 24 MB limit, page cache included, every WebDAV run finished.
- The MIPS build synced correctly in an emulator over SMB, WebDAV and SFTP.
- The engine stopped without changing the card when the source was missing or empty, the login was wrong, the server was off, the card was too full, or 50 of 202 files would have been removed.

The engine is in `engine/`, the app in `app/`, and the settings reader they share in `settings/`. The builds, in `out/`, and the earlier trials, in `rclone-test/`, are not in the repo.

## Risks to settle

- **A long sync on the Q2**, with thousands of songs, has not been run to the end.
- **FAT32** is tested on a PC only: the Q2's card was exFAT.
- **SFTP doesn't check which server answers.** The app should remember the server's key at the first connection and warn if it changes.
- **The computer's address can change.** Reserve it in the router. Names such as `my-pc.local` may not work.
- **Windows sharing** needs an account password; a PIN doesn't work.

## Phases

**1. Engine on the Q2.** Done on 17 December 2026. The results are under *Measured on a Q2*. The user closed it without the full 2,000-song sync, so the longest run so far is 400 MB.

**2. The app, set up by file.** Launcher, page, `settings.ini`, Sync, Check, Stop, the safety checks and messages.
*Done when:* every safety check and message above has been triggered on the Q2.

*State:* done on 17 December 2026. The user ran the steps in `app/CHECKLIST.md` on the Q2 and they pass.

**3. Release.** The README, the status bar icon, the MIT licence (with the licences of what is built in), then the release. There are no setup guides for each system: the README says which servers will do (decided 17 December 2026).

*State:* v1.0.0, 17 December 2026. `musicsync.zip` has all three methods, and there is one zip for each method alone. Q2 Pod's App Store installs a release's first zip by name, so the full one has to sort first. Still to compare on a Q2: SFTP with 4 requests at a time and SMB's 1 MB buffer, which were only measured on a PC.

## Later, not now

- **Changing settings on the Q2.** The Settings page edits `settings.ini` and keeps its comments.
  - Rows: method (picked from a list), address, port, share (SMB only), user, password, folder on the computer, folder on the card.
  - Each change is checked, then saved at once. A bad one shows why and isn't saved. During a sync, changes count from the next one.
  - Text boxes open with the current value, except the password's.
  - A new method keeps the user and password, goes back to its usual port and clears the folder, as SFTP's paths differ.
  - A new folder on the card leaves the old one as it is.
  - Pod can't send an empty text, so port, user, password and folder each need a **Clear** choice. It refuses 64 bytes or more; those go in the file.
  - Done when the app can be set up from nothing without a computer opening the file.
- **HTTPS for WebDAV**, with `HTTPS = true` under `[webdav]`, and plain HTTP without it. On/off settings are written `true` and `false`. First certificates from public authorities, with their list built into the engine, then `Trust this server?` for ones a server made itself: remembered, with a warning if they change. Never by turning the check off. Its speed on the Q2 has to be measured.
- **Remembering an SFTP server's key**, with the same question and warning.

## Decided by the user (17 December 2026)

1. `settings.ini` only. Changing settings on the Q2 is for a later update.
2. The names at the top of this plan.
3. Samba and OpenSSH server are installed in WSL for the tests, reachable only from this PC, and removed afterwards.
