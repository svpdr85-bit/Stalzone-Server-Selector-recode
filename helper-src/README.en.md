![STALZONE Tunnel Switcher main menu](docs/assets/screenshot.png)

[![eng](https://img.shields.io/badge/lang-English-blue)](README.en.md)
[![ru](https://img.shields.io/badge/lang-Russian-blue)](README.md)
[![Downloads](https://img.shields.io/github/downloads/SilentBless/stalzone-tunnel-switcher/total?label=Downloads&color=green)](https://github.com/SilentBless/stalzone-tunnel-switcher/releases)
[![Latest Release](https://img.shields.io/github/v/release/SilentBless/stalzone-tunnel-switcher?label=Latest)](https://github.com/SilentBless/stalzone-tunnel-switcher/releases/latest)

## Install

Requires Windows 10 or 11 (x64).

1. Download `tunnel-switcher.zip` from the [latest release](https://github.com/SilentBless/stalzone-tunnel-switcher/releases/latest).
2. Extract the whole archive.
3. Open `cli.exe`.
4. Select **Install** and approve the Windows administrator prompt (UAC).

When updating, extract the new version and choose **Install** again to update the launch helper.

## Choose a tunnel

1. Open **Select tunnel**.
2. Select a game region, a tunnel group, then a node.
3. If the game is open, restart it.

To let the game choose, select **Game default** for that region. If launch search is enabled for it, turn that off too. The change applies at the next game launch.

## Tunnel at launch

Open **Tunnel at launch** in the main menu and choose a region. At each launch, the app measures tunnels again using your search settings and skips excluded groups.

The search takes up to 15 seconds. If no tunnel qualifies, the game chooses one. Turn this mode off to use your saved manual choice again.

## Tunnel list

Choose **Export tunnels** in the main menu to save the list to `tunnels.txt`. If some regions are unavailable, the app shows which ones are missing from the file.

## Uninstall

Open `cli.exe` and select **Uninstall**. Approve the Windows prompt (UAC). Delete the folder only after the uninstall succeeds.

## License

[MIT](LICENSE)
