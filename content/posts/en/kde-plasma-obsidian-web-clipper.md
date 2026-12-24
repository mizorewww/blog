---
title: "Fixing Obsidian Web Clipper Not Working on KDE Plasma Wayland"
subtitle: "Is there anybody there?"
subtitle_source: "Walter de la Mare, The Listeners"
subtitle_url: "https://poets.org/poem/listeners"
description: "When Obsidian is already open, notes created by Web Clipper come up empty. The cause is KDE preventing the background Obsidian window from taking focus—adding a window rule fixes it."
date: 2026-05-10
tag: "Tinkering"
tags:
  - "Linux"
  - "Obsidian"
---
While using Obsidian on Plasma Wayland, I noticed that whenever Obsidian was already open, clicking **Add to Obsidian** in Chrome's **Obsidian Web Clipper** extension created a completely blank note.

The content would only show up properly if I closed Obsidian completely before clipping from Web Clipper.

## Cause

This isn't because Web Clipper failed to capture the page—it's because KDE prevented the already-running Obsidian instance from properly receiving focus.

When Web Clipper hands page content over to Obsidian, Obsidian needs to be raised and focused properly to read the incoming data. Under KDE's default window management rules, an Obsidian instance running in the background can be blocked from stealing focus, so the clipped content is never written and you end up with an empty note.

## Analysis

The key symptoms are:

- Clipping works normally when Obsidian is closed;
- Clipping produces an empty note when Obsidian is already open;
- This means the browser extension itself is working fine;
- The failure happens when Obsidian is already running and KDE prevents it from responding properly to Web Clipper's activation request.

So this is a window focus and activation permission issue in KDE, not a misconfiguration in your Obsidian vault, templates, or Chrome extension.

## Solution

Add a window rule for Obsidian in KDE: open `System Settings → Window Management → Window Rules`, click **Add New…**, and set the five properties below:

```data title="KDE Window Rule for Obsidian" note="Exact English labels in KDE Plasma 6 System Settings (paired with the Chinese UI labels shown in the screenshot below)."
Property | Policy / Match | Value
Window class (application) | Exact Match | obsidian
Match whole window class | — | No
Window types | — | All selected
Focus stealing prevention | Force | None
Accept focus | Force | Yes
```

![Obsidian window rule configuration in KDE System Settings](../../images/obsidian-kde-window-rule.png)
*Chinese-locale KDE Window Rules pane showing the five fields above: `窗口类 (应用程序)` = `完全匹配` `obsidian`, `匹配整个窗口类` = `否`, `窗口类型` = `选中所有项`, `阻止焦点抢占` = `强制` `无`, and `接受焦点` = `强制` `是`.*
