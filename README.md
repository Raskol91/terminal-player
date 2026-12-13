# Terminal Player For Spotify

Play your Spotify library in Windows Terminal. A stripped down minimal experience that doesn't distract you from enjoying your music. The best part it uses 1/10th the memory of the desktop application. 

**[Download for Windows x64](https://github.com/Raskol91/terminal-player/releases/latest/download/term-player-windows-amd64.zip)** · [Setup guide](SETUP.md) · [Keyboard shortcuts](#keyboard-shortcuts)

![Windows Terminal playing See You Again (feat. Kali Uchis) by Tyler, The Creator, with the Flower Boy cover above the Alt Music playlist.](<img width="1383" height="851" alt="image" src="https://github.com/user-attachments/assets/a2da1bb8-4631-49d1-a04e-abc1baf765df" />
) 

*“See You Again” playing in Alt Music with shuffle off. The arrow marks the current track.* [Listen on Spotify](https://open.spotify.com/track/7KA4W4McWYRpgf0fWsJZWB)

<details>
<summary>See the selection follow another song</summary>

![Windows Terminal playing Free Mind by Tems, with the selection arrow on Free Mind near the bottom of the playlist.](docs/screenshots/playlist-follow.png)

*The arrow has moved down the playlist to “Free Mind” by Tems.* [Listen on Spotify](https://open.spotify.com/track/2mzM4Y0Rnx2BDZqRnhQ5Q6)

</details>

## Play your first song

You’ll need **Spotify Premium**, a **Windows x64 PC**, and **Windows Terminal**. Use Windows Terminal 1.22 or newer for album art.

1. Extract the player ZIP and download Spotify’s Windows x64 Soloist engine. [Get Soloist](https://developer.spotify.com/personal/documentation/soloist/reference/downloads-and-updates)
2. Get your own **Spotify Developer Client ID** for library access and **Soloist key** for playback. The guide walks through both. [Windows setup guide](SETUP.md)
3. In the extracted player folder, run `.\term-player.exe`. Sign in, select **Terminal Player** in Spotify’s device picker on your phone on the same Wi-Fi, then open **Liked Songs** and press `Enter` on a track.

Soloist plays audio on your PC, so you can close Spotify’s desktop app. Next time, run `.\term-player.exe` again to use your saved connection. [Setup troubleshooting](SETUP.md#if-setup-gets-stuck)

## Keyboard shortcuts

| Keys | Action |
| --- | --- |
| `↑` / `↓` · `Enter` · `Esc` | Move, open or play, and go back |
| `←` / `→` · `Space` | Previous track, next track, and play or pause |
| `/` | Search Spotify from Home, or search within a playlist |
| `Tab` | Open Queue or return to your place in Library |
| `l` · `e` | Like the **playing** song or queue the **highlighted** song |
| `s` · `a` · `?` | Toggle shuffle, change cover size, or show every shortcut |

Playing a song from catalog search queues up to 20 more by its first credited artist. In Queue, use `↑` or `↓` and `Enter` to jump to one. To keep a Smart Shuffle discovery, press `p` when **Outside playlist** and **Add** appear. Enable Smart Shuffle from Spotify on your phone.

## Build from source

With Go 1.26 or newer, run these commands in PowerShell from the project folder.

```powershell
go test ./...
go vet ./...
.\build.ps1
```

The Windows x64 ZIP is written to `dist`.

## License and credits

Terminal Player is an independent project. Its original code and documentation use the MIT license. Spotify’s wordmark, album art, and catalog content retain their respective rights. Dependency notices ship in the Windows ZIP. [MIT license](LICENSE) · [Privacy notice](PRIVACY.md) · [Terms of use](TERMS.txt) · [Spotify design guidelines](https://developer.spotify.com/personal/documentation/design)
