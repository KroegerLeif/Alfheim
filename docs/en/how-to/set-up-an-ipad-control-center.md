---
title: "Set up an iPad control center"
description: "Mount an iPad as a home control center: open the kiosk view, add it to the home screen, keep the screen on and lock the iPad to it with Guided Access."
sidebar:
  label: "iPad control center"
---

The kiosk view at `https://<your-domain>/kiosk` shows today's chores, the household's members, pinned Home Assistant entities, what is playing and the health of the apps on one full-screen page. It works in Safari on any iPad with iPadOS 16.4 or later and needs no app. The data comes from one request, `GET /api/v1/kiosk/summary` (see the [dashboard reference](../reference/apps/dashboard.md#kiosk-summary)), polled every 15 seconds.

## Before you start

- The iPad reaches your Alfheim domain over HTTPS with a trusted certificate. A publicly trusted certificate (DNS-01) works without extra steps; with the internal CA, [trust its root on the iPad](./trust-local-root-ca.md) first.
- A household member account for the iPad. Any role can view the kiosk; playback control needs `OWNER`, `ADMIN` or `MEMBER`.
- Optional: the [Home Assistant](./connect-home-assistant.md) and [media server](./connect-media-server.md) plugins, with the entities you want on the wall pinned.

## Open the kiosk and add it to the home screen

1. Open Safari, go to `https://<your-domain>/kiosk` and sign in.
2. If the account belongs to more than one household, make the one for this iPad its default in the household app first: the kiosk has no household switcher and shows the active household.
3. Tap **Share**, then **Add to Home Screen**, and confirm. The icon opens the kiosk full screen in landscape, without Safari's address bar.
4. Open Alfheim from the new home screen icon and sign in once more: a home screen app keeps its own session, separate from Safari.

## Keep the screen on

Tap **Screen may sleep** in the top right corner of the kiosk; it changes to **Screen stays on**. The page holds a screen wake lock while it is visible and takes it again whenever it comes back to the foreground. If the button is missing, the browser has no Screen Wake Lock API; set **Settings → Display & Brightness → Auto-Lock** to **Never** instead. Keep the iPad on its charger: iPadOS refuses the wake lock in Low Power Mode, and the kiosk then says the screen cannot be kept on.

## Lock the iPad to the kiosk with Guided Access

1. Open **Settings → Accessibility → Guided Access**, turn it on and set a passcode under **Passcode Settings**.
2. Under **Display Auto-Lock**, choose **Never**.
3. Open Alfheim from the home screen icon and triple-click the top button (or the home button).
4. Tap **Start**. The iPad now stays in the kiosk; triple-click and enter the passcode to leave.

## How long the iPad stays signed in

The kiosk uses the dashboard's browser session: tokens live in the page's session storage, and an expired access token (1 hour) is renewed with the refresh token on the next request. Zitadel lets a refresh token live 30 days without use and 90 days in total, so a kiosk that polls around the clock stays signed in for up to 90 days ([token lifetimes](../explanation/authentication-security.md#native-clients)).

You sign in again when:

- the refresh token reaches its 90-day limit, or the iPad was off or the app closed for more than 30 days;
- iPadOS ends the home screen app, for example after a restart or a swipe up in the app switcher, because session storage does not survive that;
- the account is removed from the household or its password is reset in Zitadel.

The kiosk then shows the Zitadel sign-in page. Leave Guided Access, sign in and start Guided Access again.

## Check it

- The clock and today's chores appear within a few seconds.
- Tapping the check mark next to a chore marks it as done; the list updates without a reload.
- A section whose app is not installed says **Not installed on this server**; one whose plugin is off says **Switched off for this household**; one that did not answer in time says **Not reachable right now** and fills in on a later poll.

Home Assistant entities are shown read-only for now. Toggles behind the plugin's `allow_control` setting follow in [#989](https://github.com/KroegerLeif/Alfheim/issues/989).
