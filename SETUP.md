# Set up Terminal Player on Windows

You need a **Windows x64 PC**, **Windows Terminal**, and a **Spotify Premium account**. Have Spotify open on a phone or tablet on the same network as your PC for the first pairing. Use the same account in the Spotify app, Developer Dashboard, and browser sign-in. Soloist handles audio on the PC after pairing. [Spotify Soloist setup](https://developer.spotify.com/personal/documentation/soloist/tutorials/getting-started)

Read the [Privacy Notice](PRIVACY.md) and [Terms of Use](TERMS.txt) before setup.

## 1. Download both ZIPs

1. In the project's **Releases** tab on GitHub, download **term-player-windows-amd64.zip** and choose **Extract All**. Keep the extracted folder somewhere you can find it again.
2. From Spotify's official downloads page, download **soloist_release_windows_x86_64.zip** and extract it to its own folder. You'll need the full path to **soloist.exe**. In File Explorer, right-click the file and choose **Copy as path**. [Official Soloist downloads](https://developer.spotify.com/personal/documentation/soloist/reference/downloads-and-updates)

## 2. Get the two values from Spotify

| What Terminal Player asks for | Where to get it |
| --- | --- |
| **Spotify Developer Client ID** | In the [Spotify Developer Dashboard](https://developer.spotify.com/dashboard), choose **Create app**. Give it a name and a short description, choose **Web API**, and add the redirect address below. Save the app, then copy **Client ID** from its settings. |
| **Soloist API key** | Open the [Soloist key page](https://developer.spotify.com/dashboard/soloist), generate a key, and copy it somewhere private until you paste it into Terminal Player. |

Paste this exact value into the Developer app's **Redirect URIs** field and save it. [Spotify redirect URI rules](https://developer.spotify.com/personal/documentation/web-api/concepts/redirect_uri)

```text
http://127.0.0.1:18973/callback
```

The Client ID is the value shown in your app settings. Leave the Client Secret in the dashboard. The separate Soloist key goes into Terminal Player's hidden key prompt.

## 3. Open Terminal Player and sign in

1. In File Explorer, open the folder containing the extracted **term-player.exe**. Right-click the folder background and choose **Open in Terminal**. You can also open a PowerShell tab in Windows Terminal and use `cd` to go to that folder.
2. Run the command below. Review the terms when prompted. Setup then asks for the full path to **soloist.exe**, the **Client ID**, and the **Soloist API key**, in that order. Paste each value at its prompt and press **Enter**. The key is hidden as you paste it.

   ```powershell
   .\term-player.exe
   ```

3. When the browser opens, sign in and approve access with the same Spotify account you used in the Developer Dashboard. Return to Windows Terminal after Spotify responds.

## 4. Pair the device and play a song

1. In Spotify on your phone or tablet, open **Devices** and select the **Terminal Player** device shown in the terminal. If there are several devices with similar names, match the suffix displayed by Terminal Player.
2. In the terminal, open **Liked Songs**, highlight a song, and press **Enter**. You can also use **Search Spotify** if you're starting with an empty library.
3. Press **→** for the next song, **Tab** for Queue, or **?** for all shortcuts.

Next time, run `.\term-player.exe` from the same folder. Terminal Player remembers your sign-in and pairing on this PC. Spotify’s Windows desktop app is optional. [Soloist authentication](https://developer.spotify.com/personal/documentation/soloist/concepts/authentication)

## If setup gets stuck

| What you see | What to check |
| --- | --- |
| **Invalid client or redirect URI** | Match the Client ID to your Developer app and the saved redirect URI to the exact address above. Quit the player if it is open, then run `.\term-player.exe setup` to correct it. |
| **Spotify access denied** | Check that your Developer app has **Web API** enabled and that the Spotify account in the browser owns the app. If you used another account to sign in, quit the player and run `.\term-player.exe login` to choose the correct one. |
| **Terminal Player is missing in Devices** | Keep the terminal open, put your phone and PC on the same local network, and refresh Spotify's device picker. Match the account that generated the Soloist key. |
| **Soloist is missing or expired** | Get the current Windows x64 build from Spotify. Soloist builds expire after 90 days. Replace the old helper or use `.\term-player.exe setup` to point to its new location. [Soloist updates](https://developer.spotify.com/personal/documentation/soloist/reference/downloads-and-updates) |
| **The cover is missing** | Use Windows Terminal 1.22 or newer for Sixel artwork support. Use `a` to change cover size and `o` to open the track in Spotify. |

To revoke access, remove the pairing data, or clean up after uninstalling, follow [Disconnect and remove local data](PRIVACY.md#disconnect-and-remove-local-data).
