# Mac app behaviours

One line per behaviour a test can check (format: `docs/testing.md`, Behaviours). Their tests use the
built app's own window (`make e2e-window`). Some repeat what a browser test claims, where the window's
own keys, focus or menus can break it alone.

- `mac.1` The first start asks for the owner's name, finds claude and opens the first bot. From then on Reef opens at login, until Open at login in Settings is turned off.
- `mac.2` In the message box Return sends, Shift+Return starts a new line and Cmd+V pastes. Stop ends a reply. A link in a reply opens in the browser.
- `mac.3` Closing the window keeps Reef running. The Dock icon and Open Reef in the menu bar icon's menu show it again with the same chat. Cmd+Q and Quit Reef end it, and the next start has the chat.
- `mac.4` A start at login shows no window until the owner opens Reef.
- `mac.5` When `reefd` dies, it starts again and the chat goes on. When it can't start, the window says why, and Try now starts it once it can.
- `mac.6` A new bot is made in the window and answers, and a click in the sidebar goes back to the first bot.
- `mac.7` Escape in an open menu closes the menu and not the dialog under it. Escape in Settings keeps the name being typed.
- `mac.8` Tab in a dialog that just opened goes to its first control.
- `mac.9` Slack signs in from Settings through the browser, and Send on a card posts its message once.
- `mac.10` A routine is made in the side panel, and Run now brings its brief.
- `mac.11` A code job the owner asks for in the chat commits its change on its own branch, and its end reaches the chat.
- `mac.12` An HTML artifact is drawn with its script in the window, and Show in Finder selects its file.
