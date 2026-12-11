# Terminal Player privacy notice

Terminal Player runs on your Windows PC. It uses your own Spotify Developer app and your local, separately installed copy of Spotify Soloist. This notice covers the Spotify integration provided by Terminal Player.

## What the app uses

- **Spotify sign-in.** The app opens Spotify's sign-in page in your browser and receives the authorization response on your computer at `127.0.0.1:18973`. It exchanges that response directly with Spotify for access and refresh tokens.
- **Library and playback.** Terminal Player calls Spotify to show your library, search results, and playback device. It sends playback requests and sends library or playlist changes when you use the corresponding shortcuts. Spotify requests additional permission for edits when required. Artwork is fetched directly from Spotify's image servers.
- **Local storage.** Windows Credential Manager stores your OAuth tokens and Soloist API key. `%LOCALAPPDATA%\TermPlayer` holds the Client ID, path to Soloist, device name, and your choice about the terms of use. The Soloist subfolder holds its pairing session and playback cache.
- **Spotify Soloist.** Terminal Player starts Soloist on your PC and receives playback updates over a local connection. Soloist communicates with Spotify to pair and play audio under [Spotify's Privacy Policy](https://www.spotify.com/legal/privacy-policy/).

These requests go directly to Spotify. The application uses your Spotify data for the library, playback, and account actions described here. Public GitHub Issues are a way to reach the project maintainers about this notice. Share only the details needed to describe your question and keep account credentials, unredacted logs, and session files private.

## Disconnect and remove local data

1. Quit Terminal Player with **q** or close its window.
2. Open [Spotify's connected apps page](https://www.spotify.com/account/apps/) and choose **Remove Access** for the Developer app you created for Terminal Player. [Spotify's guide to removing app access](https://support.spotify.com/us/article/spotify-on-other-apps/)
3. In Windows, search for **Credential Manager**, open **Windows Credentials**, and remove the Terminal Player entries under **Generic Credentials**. Their names begin with `TermPlayer/Spotify/` and `TermPlayer/Soloist`.
4. In File Explorer, enter `%LOCALAPPDATA%\TermPlayer` in the address bar. Delete that Terminal Player folder to remove its settings and Soloist pairing and cache. If you want to stop using your Soloist key on every device that uses it, revoke it on the [Soloist key page](https://developer.spotify.com/dashboard/soloist).

When you next open Terminal Player after cleanup, setup starts again. To uninstall, you can then delete the extracted Terminal Player folder and any shortcut you created.
