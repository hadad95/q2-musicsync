# Phase 2 test on the Q2

Delete the old `.musicsync` and `.q2/apps/musicsync` folders from the card, then unzip `musicsync.zip` to the top of the card.
Q2 Pod 2.0.6 and later moves it to `.q2/apps/musicsync`.
Use the `Q2Test` songs and the same servers as before. Set `FOLDER` to `Speed` for these steps,
and to your own music once you trust it. For SMB, `SHARE` is `Q2Test`. For rclone's SFTP, `PORT` is 2022.

Start rclone's servers with `--dir-cache-time 0s` added, or changes on the computer take up to 5 minutes to show.

1. Open Library > Apps > Music Sync. It should say it isn't set up, and write `settings.ini` in the app's folder, which it names.
2. Fill in that file over USB. Put the cable away and open the app again: the Settings row shows the address.
3. Check for changes, then Sync now. Go back to the first page: its Sync now row should count the songs. Press it to
   return to the progress. Once the sync has finished, stay on the page for a while: it must not start again.
4. Press Stop sync halfway, then Sync now. It should carry on, not start over.
5. While it copies, close the server's window. After a while it should say the connection was lost.
6. Start the server again and finish the sync. During it, go back and press Sync now: the count must carry on. The finished
   page should suggest updating the library, and nothing should update by itself.
7. Delete 25 of the 50 songs on the computer, then sync. It should ask first. Try Cancel, then agree.
8. Rename the folder on the computer, then sync. It should say the folder is empty or missing, and change nothing.
9. Try a wrong password, then Wi-Fi off.
10. Plug in USB during a sync. The computer should be able to open the card.

If something looks wrong, note the step and keep `sync.log` from the app's folder. It holds the last sync only, and never the password.
11. During a sync, two arrows in a circle should show in the status bar, and go away at its end.
12. Press Check for changes during a sync. It should say that a sync is running, and stay on the first page.
13. Make Music Sync the Shortcut on Home. Beside the list, the two arrows should show large.
