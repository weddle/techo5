# Home Assistant dashboards on the screen

On the Echo Show, Echo Spot, Skylight and TECHO5 Panel app, you can open a dashboard
as a page or have it take the place of the clock. For a dashboard you made in Home
Assistant, choose **Drawn** or **Streamed**. To lay out a separate grid of tiles for a
rectangular screen, see [Tessera](#tessera-screens-preview).

| | **Drawn on the device** | **Streamed** |
|---|---|---|
| What you see | Your dashboard's content, drawn by the device in its own style, in your Home Assistant theme's colors | Your dashboard exactly as Home Assistant draws it |
| Custom cards, card-mod, button-card's JavaScript | Not drawn: a placeholder tile says which card it is | All of them |
| Taps | Instant | About a fifth of a second |
| Scrolling | Smooth | Soft while moving, sharp when it stops |
| Needs | The device's Home Assistant token ([below](#drawn-the-home-assistant-token)) | A small server, dashcast, running next to Home Assistant |
| Built-in pages (Energy, History, Logbook…) | No | Yes |

**Drawn is not a copy of your dashboard.** It reads the dashboard's cards and draws the kinds it
knows. For drawn mode, build a dashboard for the screen out of those cards. Don't expect it to look
like a dashboard built for a browser. If you want your dashboard exactly as you made it, use
Streamed.

## Quick start

If you're not sure, start with Drawn. The dashboard settings are on the device's page in
Home Assistant (**Settings → Devices & services → Devices →** your device, **Configuration**).

**Drawn on the device** (Show and Spot)

1. Connect the device to Home Assistant: on its setup page, **Network** tab, **Connect to Home
   Assistant**, and sign in. Skip this if photos, cameras or the forecast already work on it.
2. Make a dashboard for the screen: **Settings → Dashboards → Add dashboard → New dashboard from
   scratch**. Put a few tile cards on it: lights, switches, covers, thermostats, fans, players.
3. Set **Dashboard** to *Drawn on the device* and **Dashboard to show** to the dashboard you made.

**Streamed**, your dashboard exactly as Home Assistant draws it, custom cards too (Show and Spot)

1. Run dashcast in Docker on a computer next to Home Assistant
   ([`dashcast/README.md`](../dashcast/README.md)). Note its address and the key you gave it.
2. On the device's setup page, **Screen** tab, **Dashboard server**: enter `address:9555` and the key,
   and save. It says whether it connected.
3. Set **Dashboard** to *Streamed* and **Dashboard to show** to any dashboard.

**Tessera**, a separate tile editor for [rectangular screens](#tessera-screens-preview) (preview)

1. Install [Tessera Screen Manager](https://github.com/MaxGramser/homeassistant_espscreen)
   in Home Assistant. [Back up an existing layout](#tessera-screens-preview) before opening it.
2. Turn on **Tessera screen**. The TECHO5 service restarts. Look for a second device,
   "*name* tessera", when Home Assistant reconnects.
3. In Screen Manager, use the screen it discovers. Try a sensor and a clock first. You can
   leave both [action permissions](#tessera-action-permissions) off for this.
4. Save the layout and wait for **Tile settings** on the second device to say *Synced*.
   Set **Dashboard** on the main device to *Tessera*.

**Then open it:** on a Show, swipe in from the left edge of the clock; on a Spot, hold a finger on the
screen and pick **Dashboard** from the ring menu. To make it the main screen, turn on **Dashboard when
idle** (it shows in place of the clock), or set **Tap on the clock** to *Dashboard*. **Dashboard
returns to the clock after** sets how long one you opened stays up.

The rest of this page has the details.

## Timers over the dashboard

On a Show, the Skylight and the Panel, a running timer shows at the bottom right of the dashboard, with
its name and the time left. With more than one, you see the next to finish and how many more there are.
Tap it to open **Alarms & Timers**. It goes away when no timer is running. This works the same for drawn,
streamed and Tessera dashboards.

On a Spot, the ring around the edge of the screen shows the time left, as it does on the clock.

## Drawn: the Home Assistant token

A drawn dashboard needs no server, but the device reads your dashboards from Home Assistant itself,
so it needs access to Home Assistant. Without it the screen shows a QR code to the device's setup page
and says how to connect it. If photos, cameras or the forecast already work on the device, this is
done and there's nothing to do.

The easy way: on the device's setup page, **Network** tab, choose **Connect to Home Assistant** and
sign in with Home Assistant's own login. The device gets its own sign-in, listed in your Home
Assistant profile (**Security**, **Refresh tokens**) by the device's address, where you can take it back. A Home Assistant user without
administrator rights is fine for this.

Or give it a long-lived access token, once, with the device's `home_assistant` action:

1. In Home Assistant, open your profile (bottom left), then **Security**, and under **Long-lived
   access tokens** create one. Copy it; it is shown only once.
2. In **Developer Tools → Actions**, switch to YAML mode and run the action, with your device's node
   name in place of `office` (start typing `home_assistant` and pick yours from the list), Home
   Assistant's local address, and the token:

   ```yaml
   action: esphome.office_home_assistant
   data:
     url: "http://192.168.1.10:8123"
     token: "paste the token here"
   ```

The device keeps both from then on. The setup page's **Screen** tab says whether the device has access
to Home Assistant, and with none, points to **Connect to Home Assistant** on the **Network** tab. More on the address (a
`.local` name, `https://`) is in [setup step 1](setup.md#1-give-the-device-access-to-home-assistant)
and under [the action itself](actions.md#connect-the-device-to-home-assistant).

## Turning it on

Everything is on the device's page in Home Assistant: **Settings → Devices & services → Devices →**
your device. In the **Configuration** card (expand it if it ends in "+ N entities not shown"). The
setup page's **Screen** tab has the same settings, except which dashboard to show and **Dashboard without its header**:

- **Dashboard** offers *Off*, *Drawn on the device* and *Streamed*. Rectangular screens
  also offer [*Tessera*](#tessera-screens-preview).
- **Dashboard to show**: which dashboard, from a list of yours and their views. The list updates by
  itself within about five minutes of a dashboard being added, renamed or removed, when the device
  reconnects to Home Assistant for a moment to show it. Each view is a choice of its own, and the list
  holds 100: past that, every dashboard still has its first view listed, and some later views are
  left out (`dashboard_path` reaches any of them). *Automatic* is the Rooms
  dashboard when drawn, and your default dashboard when streamed. Home Assistant's built-in pages are
  at the end, marked *(streamed only)*, and after them the web pages your dashcast server lists, as
  *Web: name* ([Web pages](#web-pages)).
- **Dashboard when idle**: shows the dashboard instead of the clock whenever nothing else is on the
  screen.
- **Dashboard returns to the clock after**: how long a dashboard you opened stays up untouched before
  the clock comes back: 30 seconds, 1, 2, 5 or 10 minutes, or *Never*. It's 10 minutes until you
  choose. A dashboard Home Assistant put up (`dashboard_show`) stays until it's hidden.
- **Dashboard tiles** (Show only, drawn only): *Normal*; *Large*, taller tiles across the whole
  width; or *Fill the screen*, which lays a view of up to nine tiles out over the whole page, like
  four lights in a 2×2 grid. A view with anything other than tiles on it is drawn *Large*. A view
  with **one** heading, markdown or tile card on it is a [warning page](#a-warning-page-one-large-card).
- **Dashboard tile layout** (Show only, drawn only): *Side by side*, a tile's icon beside its name and
  state; or *Name below*, a smaller icon and the state along the top and the name under them, across
  the tile's whole width. Name below tiles are a little taller, and a long name has more room, which
  suits a large **Text size**. It works with every size of **Dashboard tiles**.
- **Show dashboard handle** (Show only, on by default): the short bar on the dashboard's left edge that
  says how to leave it. At night it is drawn in the night light's dim red instead of its day light. Off, it
  is not drawn and a tap at the edge goes to the page; a swipe in from the left edge still puts the
  dashboard away.
- **Dashboard without its header** (streamed only): hides Home Assistant's top bar, which on a small
  screen takes a real slice of it. It works on your dashboards and on the built-in pages (Energy,
  History, Logbook and the rest), with nothing to install and no change to the dashboards themselves,
  so phones and tablets still see them as they were. On Energy the bar also holds its view tabs, so
  they go with it. It needs a dashcast image newer than v0.9.5; an older one shows the bar.

  If you would rather hide the bar in a dashboard's own configuration, the
  [kiosk-mode](https://github.com/NemesisRE/kiosk-mode) card (HACS) works with dashcast too:
  `kiosk_mode:` with `kiosk: true` at the top of the dashboard's YAML. That applies to everyone who
  opens that dashboard, so give the screen a copy of its own.

Each device has its own settings, so the kitchen and a bedroom can show different dashboards.

## Using it

**Echo Show**

- Swipe in from the **left edge** of the clock to open the dashboard. The same swipe, or saying
  "go home", takes it away. When the dashboard is the idle page, that brings the clock up for two
  minutes.
- Or set **Tap on the clock** to *Dashboard* (on the screen under Settings → Display, on the setup
  page, or in Home Assistant), and a tap on the clock opens it. With **Dashboard returns to the clock
  after** set to a minute, that makes a hallway panel: a tap for the dashboard, the clock back when
  you walk away, and the wake word for Assist. At night, a tap on the night light or the night clock
  opens it too, at the night light's level (to turn on a light in the dark, say), and the night
  screen comes back when it closes. With any other choice, the night screen ignores a tap.
- The screen's own edges still work over it: down from the **top** is the settings, in from the
  **right** the drawer. A finger that starts on a tile always goes to the tile, even at an edge.
- **Opening a view in another mode:** [`esphome.<node>_dashboard_show_view`](actions.md#show-or-hide-the-dashboard)
  takes `path` and `mode` (`drawn`, `streamed` or `tessera`) to open one view in another mode
  without changing the saved **Dashboard** setting. When `mode` differs from the saved mode (and the
  saved mode is not **Off**), the first swipe in from the left edge (or tap on the handle) returns
  to your saved dashboard, and the next swipe goes to the clock. `dashboard_hide`, "go home" and
  **Dashboard returns to the clock after** go straight to the clock. A Mushroom button on a Drawn
  dashboard can call `esphome.<node>_dashboard_show_view` directly with `perform-action` (see
  [Show or hide the dashboard](actions.md#show-or-hide-the-dashboard)).

**Echo Spot**

- Hold a finger on the screen for the ring menu, and pick **Dashboard**. Pick it again (it then says
  *Clock*) to go back.
- Or set **Tap on the clock** to *Dashboard* (on the Spot under Settings → Display, on the setup
  page, or in Home Assistant), and a tap on the clock opens it. The red night clock still only lights
  up when tapped.
- On the dashboard, a finger held still and then lifted brings the ring menu up.

**Drawn dashboards**

- **Tap** a tile or a row to do what it says: lights, switches and fans toggle, covers open or close,
  players play or pause, scenes and scripts run, a card's own tap action does what it is set to (a
  *Toggle* on a scene turns it on, and on a button presses it, as in Home Assistant).
- **Slide** a finger along a light, cover, thermostat, fan or media player to set its brightness,
  position, temperature, speed or volume. A fan slides only when it can set its speed, and it moves in
  the steps the fan takes. The tile fills as you slide, and it is set when you let go. A tile
  you can slide has a track along its foot, with a bar on it up to the level; a light that is off keeps
  the empty track.
- **Tap a thermostat** whose card sets no tap of its own:
  - on the Show (a long press too), for a sheet over the page, headed with the tile's name (the
    card's own where it sets one, as Wiser names every room's thermostat the same): the temperature
    where it is, the one it is set to with a step down and up (the low and the high of a range in
    heat/cool), its modes, its presets when it has any (eco or away, or a Wiser room's boosts for 30
    minutes to 3 hours, its cancel and its next scheduled step; more than the screen holds go a page
    at a time, the last chip **More**), and **Done**. A preset is named in Home Assistant's words,
    and the one it is on is lit, or said after its mode on the line under its name when it is none
    of them, as a Wiser room's "Boost 42m" is. The tile says it too, in the mode's place: "21° ·
    Boost 42m to 23°".
  - on the Spot, which has no room for a sheet, a tap on the left third of its tile sets it a step
    cooler, and on the right third a step warmer; the middle does nothing. A thermostat that is off
    or keeps a range has no one temperature to step.
- **Tap a vacuum** whose card sets no tap of its own: on the Show (a long press too), for a sheet
  with start or pause, return to dock, spot clean, locate, and its suction speeds when it has them. A
  vacuum tile whose card sets a tap of its own keeps it and opens no sheet.
- **Long press** (Show only; on the Spot a long press is the ring menu):
  - on a light that has whites or colors, for a sheet of them. The light follows your finger.
  - on a fan, for a sheet with an on/off switch, its speed (a slider, in the steps the fan takes), its
    direction (forward or reverse) when it can turn either way, and its preset modes when it has any.
    Each control is there only when the fan has it. A fan tile whose card sets a tap of its own has
    no sheet.
  - on a media player, for a sheet with its controls, its volume, the speakers it can be grouped
    with, and, with Music Assistant, your favorite playlists and radio stations. The favorites need
    the device's token to belong to a Home Assistant administrator; with any other token the sheet
    says so and shows the rest. Its **Library** button opens the whole music library (see
    [Music library](#music-library)).
  - The sheet opens while your finger is still down. On a tile that has no sheet (a lock, a cover, a
    switch) a long press does nothing: only a tap works the tile.
- **Drag** up and down to scroll.

**Streamed dashboards** work as the page itself does: tap, and drag to scroll. On the Echo Show (and the
Skylight and Panel builds), tapping a text field on the page (a search box, a text helper, Assist's text box) brings up the
device's keyboard, starting from what's already in the field. Each key goes to the page as you type,
so a card's search follows along. **Done** presses Enter and puts the keyboard away; **Cancel** puts
it away. A password shows as stars, and in a text area Done doesn't add a new line. This needs a dashcast
server from TECHO5 v1.6.37 or newer; an older one shows no keyboard. The keyboard has English letters
and symbols only, and a field in a frame from another site on the page doesn't bring it up.

## Alarms

On the Echo Show and the Echo Spot, a card can open the device's alarms: give it a tap action that
navigates to `#techo5-alarms`. The settings open on Alarms & Timers, to add an alarm or open one in
its editor; **Done** goes back to the dashboard.

```yaml
type: button
name: Alarms
icon: mdi:alarm
tap_action:
  action: navigate
  navigation_path: "#techo5-alarms"
```

Home Assistant itself has no view of that name, so the same card does nothing in a browser.

## Weather

On the Echo Show and the Echo Spot, a card can open the weather page on the device it is tapped on:
give it a tap action that navigates to `#techo5-weather` for the forecast, or `#techo5-radar` for the
rain map, the page a question about the weather brings up. On a dashboard shared by several devices,
each opens its own page, which the `weather_show` and `radar_show` actions can't do, as they name one
device. On a dashboard opened from the night light, the page shows over the red night clock at the
night light's level, and the dashboard comes back after it. A device set to no weather does nothing.

```yaml
type: button
name: Rain map
icon: mdi:weather-pouring
tap_action:
  action: navigate
  navigation_path: "#techo5-radar"
```

Home Assistant itself has no view of these names, so the same card does nothing in a browser.

## Music library

On rectangular screens, a Drawn or Tessera dashboard can open Music Assistant's library.
The Echo Dot and the Echo Spot don't have it.

**Opening it**

- On a Drawn dashboard, hold a player for its sheet and tap **Library**. On a
  [Tessera player](#music-on-a-tessera-page), open the card and look for the playlist
  icon. The button appears when Music Assistant can play to that player.
- On a Drawn dashboard, you can also give a card a tap action that navigates to
  `#techo5-library`. With a media player as its `entity`, the library plays on the
  matching Music Assistant player. Without one, it plays on this device.
- From Home Assistant, use the [`library_show` action](actions.md#show-the-music-library)
  to open a category. An automation or sentence trigger can do this.

Here's an example button for a Drawn dashboard.

```yaml
type: button
name: Music
icon: mdi:bookshelf
entity: media_player.kitchen
tap_action:
  action: navigate
  navigation_path: "#techo5-library"
```

Home Assistant itself has no view of that name, so the same card does nothing in a browser. If no
Music Assistant player can be found, the library still opens for browsing, Play and Shuffle are
grayed out, and a line at the top says so.

**What it shows**

Tessera uses a category page. Follow the back arrow to return to the categories and
again to close the library. The description below uses the Drawn dashboard's tabs.

- Tabs along the top for **Artists**, **Albums**, **Playlists**, **Tracks**, **Radio** and search
  (the magnifier). Each tab is a grid of large covers with names under them; artists are round.
  Drag up and down to scroll. More of the library is loaded as you near the end.
- If Music Assistant's library has saved tracks but no artists or albums of its own, the Artists and
  Albums tabs are made from those tracks, and say "From your saved tracks". An empty tab says so,
  with a button to the search.
- Tap an artist for its picture, its albums in a row you drag sideways, and its top tracks. Tap an
  album or a playlist for its cover, **Play** and **Shuffle**, and its tracks with their lengths.
  **Back** goes back to where you were, and **Done** closes the library.
- Tap a track in an album, playlist or artist's top tracks to play from that track onward, in order
  and up to 100 tracks in all. Tap a search hit or a radio station to play that item alone. **Play**
  and **Shuffle** play the whole album, playlist or artist. Whatever plays replaces what was
  queued. What you tapped lights up, and the library closes. It returns to Now Playing when the
  music plays here, or to the media sheet of the speaker you opened the library from.
  The **Library** button on Now Playing returns to the library. While Music Assistant music plays,
  the round **Queue** button in the footer opens the Queue tab to show what plays next. AirPlay,
  Bluetooth and the device's own stations have no queue there, so they have no Queue button.
- Search opens the on-screen keyboard. It finds artists, albums, playlists, tracks and radio
  stations, in the library and in your music services, each kind in a row of its own.
- A second row of tabs has **Podcasts** and **Audiobooks**, with icon tabs for favorites, recently
  played, the queue and browsing. A series of audiobooks is one tile that opens its parts in order.
  Both tabs start with **Continue listening**, what you have started, a tap away. A started book or
  episode has a bar along its cover, and a finished one a check.
- A book's page has its authors, narrators, publisher, year, length and description above its
  chapters, and **Resume at** the place Music Assistant kept (the same on every device and in Music
  Assistant's own app, for the user the device's token belongs to) or **Start over**. Hold a book or
  an episode for the same, its details, Play next and Add to queue.
- While an audiobook or a podcast episode plays, Now Playing and the music strip have back and
  forward 30 seconds in place of previous and next, and a speed button (0.75× to 2×).
- While Music Assistant music plays on the device, the star on Now Playing and the music strip (and
  on the Echo Spot's music face) shows whether the track is one of Music Assistant's favorites, for
  the user the device's token belongs to, and is filled when it is. Tap an empty star to add the track
  to the favorites, and a filled one to take it out. For other music, and for a player followed from
  another room, the star saves what plays as before and fills in once saved.

**What it needs**

The library is read from Music Assistant directly, with the address and token set on the setup page
(**Sound**, under **Music Assistant**). Without them, the library says so and shows nothing
else. The music plays through Home Assistant, as the media sheet's favorites do.

## What drawn mode draws

| Home Assistant card | On the device |
|---|---|
| Tile, button, entity, light, thermostat, and the Mushroom entity cards | A tile: icon, name, state, tap; a slider for lights, covers, thermostats, fans and media players. A name too long for its tile is drawn smaller, then on two lines, and only what still does not fit is cut short with …. Under a heading (or a Glance or Entities card with a title, for its own tiles or rows), a name Home Assistant gives the entity is shown without the heading in front of it: under *Master Bedroom*, "Master Bedroom ceiling light" is "Ceiling light". A name the card gives is shown as it is |
| Entities | A card of rows, with a switch for anything on or off |
| Glance, Mushroom chips | Tiles |
| Heading, Mushroom title | A heading |
| Markdown | A card of text (formatting reduced to plain words) |
| Mushroom template | A tile, with its templates rendered by Home Assistant |
| Sensor, history graph, statistics graph, mini-graph-card, apexcharts-card | A graph of the recent history |
| Gauge | A gauge, with its severity colors |
| Picture entity (a camera), picture glance, picture | The picture; a camera updates every few seconds. A tap does what its `tap_action` says, such as opening a room's view. The only card of a view fills the screen, the whole picture shown, kept as sharp as the screen. A picture that won't load says so on its card and is tried again in 30 seconds, then less often; an image picked in Home Assistant's media browser (`media-source://`) is fetched through Home Assistant. An image follows its server's caching headers: `Cache-Control: no-store` or `no-cache` has it fetched again when the page next changes (every 2 seconds at most), `max-age` keeps it that long (up to 10 minutes), an `ETag` or `Last-Modified` is checked rather than fetched whole, and with none it is fetched every 10 minutes |
| Picture elements | Its picture (`image` or `camera_image`) drawn whole, at its own shape; as the only card of a view it fills the screen. Each element is a tap where its `style` puts it, with `left` and `top` in % as the element's center, the way Home Assistant places it, and `width` and `height` in % when given. A `transform` replaces that centering, as in Home Assistant: `translate(x, y)`, `translateX(x)` and `translateY(y)` in % move it on their own axes, and a move in pixels counts as none. A tap does what the element's `tap_action` says; a service button runs its own `action` (or `service`) with its `data` and `target`. An icon shows its icon, in the style's `color` when it gives one; a state icon and a state label show their entity, the label's words on a see-through pill so they read on any picture; a service button shows its title. An image and a state badge are only their tap, the picture being what shows them. An element whose style makes it invisible (`opacity: 0`, a transparent `color` such as `transparent`, `#00000000` or `rgba(0, 0, 0, 0)`) is drawn as nothing and is still a tap; one with `display: none` or `visibility: hidden` is neither drawn nor a tap, as in Home Assistant. Conditional elements follow their conditions; custom elements, and ones placed in pixels or with `right` or `bottom` rather than `left` and `top`, are left out. A picture up to 4096 by 4096 is shown (a 16-bit PNG up to about 2900 by 2900); one larger, or one that won't load, says so, and its elements are still placed and tapped. It can have the [weather over its picture](#weather-over-a-picture) |
| Any card whose `tap_action` has a `confirmation` | Shown, but a tap does nothing: there is no way to ask first on the device, so it is not done on one tap |
| Grid, vertical and horizontal stack, layout-card | Their cards, in place. A grid of pictures with `columns` set is a gallery, up to three across, one per row in a narrow column; a grid without `columns` stays one under another here, where Home Assistant would put three across |
| Conditional, and any card's or section's *visibility* | Hidden when its conditions are not met, as Home Assistant would, including screen-width rules and time rules (`after`, `before` and `weekdays`, at the device's time and looked at again each minute). A state or number condition names its entity as `entity` or `entity_id`; one that names no entity is about the card's own entity, as in Home Assistant. One that names no entity where the card has none of its own (a section, a conditional card), or a state condition with neither `state` nor `state_not`, is never met, so the card stays hidden |
| Anything else | A tile naming the card, saying it is shown when streamed |

Sections are laid out in columns, as Home Assistant lays out a sections view: two on an Echo Show,
one on the Spot. A dashboard Home Assistant generates by itself (the default *Overview*, until you
take control of it) is drawn as the Rooms dashboard: every area, with its lights, switches,
thermostats, covers, players, locks, doors and windows.

Within a section, tiles sit two abreast on a Show. A tile card's **grid_options** (the Layout tab in
Home Assistant's card editor) change that for one tile: `columns: 12` (or `full`) puts it on a line
of its own across the whole section, and `rows: 2` makes it twice as tall (up to four), with a bigger
badge and text to match. For a big "All lights" tile above the rest:

```yaml
type: tile
entity: light.all_lights
grid_options:
  columns: 12
  rows: 2
```

Any other width is drawn as a normal tile. On a view with only a few tiles, **Fill the screen** keeps its even grid and
ignores grid_options; larger views still follow them.

A change you save in Home Assistant's dashboard editor shows on the device within a second or two.

A tap that opens another view keeps the page you tapped on up until the new view and its
full-screen pictures are ready, for a second and a half at most. The last few pictures are kept, so
going back to a view you just left draws it at once.

### Weather over a picture

A Picture elements card can have the weather over its picture: rain, snow, sleet, hail, fog or wind, as on
the weather page. The buttons and labels stay on top and work as before. Add `techo5_weather: true` to the
card in its YAML:

```yaml
type: picture-elements
image: /local/my-house.png
techo5_weather: true
elements: []
```

It shows the weather the device shows, from the same source. **Weather animation** turns it off with the
rest. A storm is rain without lightning, and a clear or cloudy sky leaves the picture as it is. The weather
stands still while something is over the picture, such as a light's card or the volume.

### Card colors

A tile card's `color` (and Mushroom's `icon_color`) is used: Home Assistant's names (`red`, `amber`,
`deep-orange`, `blue-grey` and the rest of its palette), `var(--red-color)`, `#rgb`, `#rrggbb`, `rgb(r, g, b)`
or a list of three numbers. It tints the tile's round badge and its icon. As in Home Assistant, a
sensor shows its color always, while a light, switch, cover or other thing that is on or off shows it
only while it is on; an unavailable tile never does. `primary`, `accent` and names the device doesn't know
leave the theme's colors in use.

### A warning page: one large card

With **Dashboard tiles** on *Fill the screen*, a view of exactly one heading, markdown or tile card
is drawn as a page of that card alone, with its words as large as the screen takes them, so it can be
read across a room:

- **Heading**: one big line (or a few, for a long one) in bold, with the subtitle under it.
- **Markdown**: its title, smaller, above its paragraphs; the paragraphs are set as large as they fit.
- **Tile or entity card** with no slider or switch: the icon, the state in very large letters, and the name under it. If the
  tile has no state to show, the name is the large line. A tap on the page does what the tile's tap does.

A `color` on the card fills the whole page with it, with white or black words, whichever reads better.
A heading and a markdown card take `color` the same way (Home Assistant doesn't define one for them;
the device reads it). With no color, the page uses the theme's. A view with anything more than that one
card, or any other **Dashboard tiles** setting, is laid out as usual. A single tile that has a slider
(a light's brightness, a cover's position, a thermostat, a fan's speed) or a switch keeps its usual full-screen tile, so
the slider and switch still work; only a tile without controls gets the full page.

This takes the place of a separate "drawn text size": the page's words are fitted to the screen's size,
so **Text size** does not change them. To use it, make a dashboard whose view has just that card, for
example:

```yaml
type: markdown
content: "# HOME SERVER DOWN"
color: red
```

For a pop-up that needs no dashboard, see
[Reading it from across the room](actions.md#reading-it-from-across-the-room).

### A dashboard for the screen

The simplest way to get a good drawn dashboard is to make one for it: in Home Assistant, **Settings
→ Dashboards → Add dashboard → New dashboard from scratch**. Use a sections view, and the cards
from the table above. Then pick it in **Dashboard to show**. A card's visibility can hide it on
narrow screens, so one dashboard can show more on a phone than on the Show.

### A room at a time (Spot)

With **On-device dashboard layout** set to **Rooms** (the device's **Configuration** card, or the setup
page's **Screen** tab; **Cards** is the page of cards above), the Spot draws a drawn dashboard one
room at a time, on a page that never scrolls. Each section of a sections view that has a **heading**
card is a room. What goes where comes from the kind
of card, not its order:

| In the section | On the Spot |
|---|---|
| The heading card | The room's name, at the top. A tap lists the rooms, with how many lights each has on; a tap on one opens it. |
| The heading's badges with no action | The line under the name: each badge's icon and what it shows (its state, its name, or both, as its content says). |
| The heading's badges with an action (a tap, a hold or a double tap that is not *Nothing*) | Round buttons, up to four, lit while their entity is on. A tap does the badge's tap action; a hold or a double tap does nothing yet. |
| Tiles directly in the section | The big tile in the middle, one at a time: ‹ › or a swipe across it goes to the next. A tap does its tap. The dial along the rim sets its level (a light's brightness, a cover's position, a thermostat's temperature, a fan's speed or a player's volume): slide a finger along the rim and let go to set it. A light follows while you turn (about every half second), so you can watch the room change; everything else gets its level once, when you let go. |
| The first grid (or horizontal stack) | A row of small tiles, three at a time; a swipe across them goes to the next three. |
| The section's background (*Background* in the section's settings) | The room's ground: its color over the page at its opacity, as Home Assistant draws it, whatever skin is worn. Without a color, the page's card color. |
| A card's visibility | Kept: a card Home Assistant hides, by an entity's state, a number, the time of day or the weekday, is not there on the device either. A condition about the person signed in (user, location) does not hide anything, as the device signs in as nobody in particular. |
| Anything else | Left out here, so a graph or a markdown card can stay on the dashboard for the browser. |

Badge and section visibility work as in Home Assistant. A badge for a CO₂ level that is shown only
while it is high appears on the Spot only then. A badge or a tile whose tap is *Toggle* on a scene
turns the scene on, as in Home Assistant.

The page opens on the room whose heading is the name of the device's own area in Home Assistant
(ignoring case, spaces and punctuation), or on the first room. When the dashboard is put away, it
opens there again next time. The pill at the foot opens the ring menu, as a long press does. To hide it, turn off
**Show menu button on the Rooms page**, on the device's **Configuration** card or the setup page's
**Screen** tab. A dashboard without any section with a heading is drawn as cards.

```yaml
type: sections
sections:
  - cards:
      - type: heading
        heading: Office
        badges:
          - entity: sensor.office_temperature
          - entity: binary_sensor.office_occupied
          - entity: scene.office_focus
            icon: mdi:target
            tap_action:
              action: toggle
      - type: tile
        entity: light.office_overhead
      - type: tile
        entity: light.office_desk
      - type: grid
        cards:
          - type: tile
            entity: scene.office_evening
          - type: tile
            entity: switch.office_fan
```

## Setting up Streamed

Streamed needs **dashcast**, a small server that runs a headless Chrome next to Home Assistant. It
is a Docker container of its own, not a Home Assistant add-on. It
opens the dashboard at the device's screen size and sends the device only what changes, as pictures.
It sends where the screen was touched back, and replays it on the page. The connection is encrypted
with the key you give both ends, and dashcast only ever shows dashboards: Settings and the other
admin pages are refused. See
[`dashcast/README.md`](../dashcast/README.md) to run it with Docker.
For devices that must be shown as different Home Assistant users, see
[More than one Home Assistant user](../dashcast/README.md#more-than-one-home-assistant-user).

Then tell the device where it is, either:

- on the device's **setup page**, **Screen** tab, **Dashboard server**: the address
  (`host:9555`) and the key; or
- with the action **`esphome.<node>_dashboard_server`**, `address` and `key`.

…and set **Dashboard** to **Streamed**. Saving the server on the setup page tries it at once and says
whether it works: connected, can't reach it, or it didn't take the key.

The streamed page is your real dashboard, with everything on it. The device's demo mode for
screenshots does not cover it.

When the screen turns off, dashcast keeps the dashboard ready for 5 minutes, so it is back at once
when the screen wakes; after that it loads again, Home Assistant's logo first. If your screens stay
off for long, whoever runs dashcast can keep it ready longer with `DASHCAST_WARM_FOR`, and set how many
are kept with `DASHCAST_WARM_COUNT` ([`dashcast/README.md`](../dashcast/README.md#settings)).

### Web pages

dashcast can also show web pages that aren't Home Assistant's: a status page, a photo site, an art
feed, a page of your own. Whoever runs dashcast lists them by name in `DASHCAST_PAGES`
([`dashcast/README.md`](../dashcast/README.md#web-pages)), and each appears in **Dashboard to show**
as *Web: name*. Choose one with **Dashboard** set to *Streamed*:

- **As the screensaver:** turn on **Dashboard when idle**, and the page shows in place of the clock
  whenever nothing else is on the screen.
- **As a page of your own:** open it the way you open a dashboard. Touches go to the page, except at
  the screen's edges, which take it away as they do a dashboard.

A device asks for a page by its name only, and dashcast opens it apart from Home Assistant, with no
sign-in in it, and keeps it on its own site. A web page can't be drawn on the device: it needs
*Streamed*. If the screen says a page's address "goes on to" another site, list that address in
`DASHCAST_PAGES` instead.

## Tessera screens (preview)

[Tessera Screen Manager](https://github.com/MaxGramser/homeassistant_espscreen) sends
pages of tiles through Home Assistant. TECHO5 draws them on the device. An earlier preview
received a layout, drew a page and handled taps on a Show 5. The checks for this revision
used simulated data and Screen Manager 0.4.135 offline. It still needs testing on hardware.

**Back up your layout before opening it.** Screen Manager 0.4.135 normally lists TECHO5
as an unknown board. It can hide sections in the editor and remove them on save, leaving
the tiles behind without their group, sidebar or console. Try changes on a copy. Keep
the device's own identity and firmware. Skip the steps for flashing an ESP32.

### Start with a layout the manager can save

1. Turn on **Tessera screen** in **Configuration** on the main device in Home Assistant.
   It starts off. The TECHO5 service restarts. Look for "*name* tessera" and check its
   **Screen layout**. **Device name**, **Screen features** and **Screen firmware** help
   Screen Manager identify the screen and choose a layout format. **Screen firmware**
   gives a compatibility version. Check the TECHO5 release separately.
2. Start with the automatic grid. Try a sensor and a clock on one page and a full-page
   **Name and status** player on another. Set the player's **On tap** to **View only**.
3. Save in Screen Manager. When **Tile settings** says *Synced*, the layout has arrived.
   Check the result on the screen. An import can keep an option the editor hides for a
   new tile. Saving can also change a control or reject a size.
4. Set **Dashboard** to *Tessera*. Swipe in from the clock's left edge or turn on
   **Dashboard when idle**. Try the arrows and dots to move between pages.

Options the editor may hide include the Dock, clock faces and seconds, light presets,
**Filled with light** (Glow), Sky, the window style for covers, large vacuum controls,
template and to-do tiles, daily energy tiles and Album cover. It can describe a text
helper as read-only even when the screen can edit it.

### Tessera action permissions

Both permissions can stay off for viewing. Check them separately before using an existing
layout. Changing one leaves the other in effect.

| Setting | Where to find it | What it allows |
| --- | --- | --- |
| **Allow the device to perform Home Assistant actions** | The device's ESPHome integration options in Home Assistant | Direct actions such as dimming a light or changing a helper. This setting applies to the device as a whole. |
| **Tessera manager actions** | **Configuration** on the main device while **Tessera screen** is on | [Requests to Screen Manager](#optional-manager-actions), including buttons, task changes and speaker choices. Some controls also need direct actions. |

**Tessera manager actions** starts off and keeps its setting when you switch **Tessera
screen** off and on again. Enable it only for a manager and layout you trust. Review tap
and hold actions first. A button can run a script even with direct actions disabled.
Use a disposable helper to try direct actions.

TECHO5 saves the layout locally. Keep private information out of page names, tile labels,
top bar readings and action arguments. A header can arrive as plain text without any
privacy information. Home Assistant can log the arguments of a blocked action. Put private
settings in a Home Assistant script and check what running it allows.

### Tessera grids and tile sizes

**Screen layout** gives the drawing size in pixels, then the grid in columns by rows.

| Screen | Pixels | Automatic grid |
| --- | --- | --- |
| Lenovo Smart Clock | 800×480 | 4×2 |
| Echo Show 5 | 960×480 | 4×2 |
| Lenovo Smart Display 7 | 1024×600 | 5×3 |
| Echo Show 8 and Lenovo ThinkSmart View | 1280×800 | 4×3 |
| Skylight | 1920×1080 | 5×3 |

The Panel app uses its whole drawing area, including in [portrait](panel.md#portrait).
Each side can be 240 to 1920 pixels. The short side gets two cells below 600 pixels and
three otherwise. The long side gets as many as fit, up to eight. An 800×480 Panel gets
3×2 and a 480×800 Panel gets 2×3. Until the app opens, TECHO5 uses the last size or, on
first start, the Show 8's grid. Tessera is unavailable on the Echo Spot and Dot.

To change the grid, use **Tessera grid** on the main device. The choices allow at least
120 pixels per cell each way, before the header, footer and gaps. A cell can be up to
twice as long one way as the other. The largest choices are 8×5 in landscape and 5×8
in portrait, where they fit. Choose *Automatic* to go back. Check the tile positions in
Screen Manager after changing the grid.

A tile can use one cell, two side by side, two stacked, a 2×2 square, another rectangle
such as 3×2 or the whole page. The screen accepts up to eight pages and 64 tiles in all.
The manager checks each choice. A bedside clock needs the whole page. A page shortcut
needs a smaller tile. Give a forecast or Sun path at least two columns. On a single row,
a light with brightness and presets can lose the dimmer. Try a taller tile for both rows.

### Pages, tiles and details

- The top bar follows the layout, including an explicitly empty list of items. A section can
  group tiles under an icon, title and live reading. Its contrast can apply to the background
  alone or include the tiles. Ungrouped tiles keep their original cells. A sidebar can show a
  trend or a task summary. A console can offer keys and dials. Drag a dial to adjust it.
- Swipe sideways inside the dashboard or use the arrows at the bottom. Tap the dots or swipe
  up from the footer to open the page chooser. Pause briefly after an arrow. A tap on
  the dots within 700 milliseconds can keep turning pages. Swipe down to close the chooser.
  The **In the Dock** setting, when supplied, can hide a page from the chooser while
  keeping it in the swipe order. With no choices the dots can select pages directly.
  Swipe sideways in the Dock for more pages or swipe up again from the footer to go Home.
- A page shortcut uses the page's number in the layout, counting from one. A detail page
  can have a shortcut even if swipes skip it. Use **Back** to return to the previous page,
  or Home if there's no previous page. Look in the header for Back if the footer is hidden.
- The ordinary **Settings** shortcut opens TECHO5's own settings, with the usual PIN
  protection. Use those settings for display preferences such as brightness and night
  mode. On very small Panels the settings can be hard to read.
- Start navigation inside the page, away from a control or a side edge. Swipe over the name
  beside a slider or stepper to turn the page. On a plain dimmer the entire face can adjust
  brightness. Sliders, lists and open sheets have their own gestures. The clock's upward
  gesture is separate. When **Tap on the clock** is *Assist*, tapping empty space, the page
  title or the clock in the top bar can start Assist. Tapping an unlinked sensor reading in
  the top bar won't start Assist.
- Home Assistant can [select a page by title, number or ID or display it for a limited time](actions.md#show-a-page-for-an-activity).
  Select an ID if a page title might change or be repeated.

The *tessera* device's configuration entities control **Page buttons**, **Show home button** and
**Swipe between pages**. These start on. The Home button also needs a layout that includes it.
Keep a way to move between pages if you hide the footer. **Loop pages**, **Back to page 1**
and **Back to page 1 on standby** start off. Both return settings use your layout's Home page.
Set **Back to page 1 after** between 30 and 3600 seconds (default 120). The separate
**Dashboard returns to the clock after** setting controls how long a dashboard you opened
by hand stays up.

For a tile icon, use **Automatic** or choose a symbol from the manager's list. A missing
Home Assistant icon can get a default symbol. Screen Manager can reject an unlisted name
or `none`. Where a layout explicitly hides the tile icon, controls can still have their
own symbols. Emoji inside a label can disappear before the text reaches the screen.

**Roll a long name** and **Roll a long second line** work independently. On eligible tiles
long lines advance a section at a time. A short line stays still.

### What a tap does

For an ordinary read-only tile, set **On tap** to **View only** and clear custom tap and
hold actions. Check both again after saving. A custom tap can replace **View only**.
**Large value** (Watch) hides controls on the tile. You can still open a card or run an
action by tapping or holding it. A clock can still show local information on a hold.

With **Automatic**, tap the body of a light or switch to toggle it, a scene to run it,
or a cover, player or remote to open its controls. **Open control** opens the available
card. A custom action can change what tapping the body does, even on a shortcut.
Check any keys and sliders still shown. They have their own actions. Use the card if
a small tile has no room for all its controls.

For a direct **Perform action**, the screen accepts supported operations and fields for
the tile's own entity. It rejects a different target or a template to run in Home Assistant.
Number increments and selector steps take no extra fields.

While Home Assistant reports an empty or unknown state for a light, switch, input boolean,
fan, automation, humidifier or siren, the tile waits for a new reading. This also pauses
fixed actions and manager buttons on that tile. No press is queued. Use a separate button
for an independent action. You can still run a scene or press a button for the first time.

### Lights, climate and appliances

- **Lights.** The automatic tap calls `light.toggle`. If an automation just changed the
  light, Home Assistant toggles its current state. Choose a fixed Turn off action to
  avoid switching it on. Hold the tile for the card unless you set a custom hold.
  Drag a slider and lift to send the change. Use the brightness slider to dim, the
  Kelvin scale for white and the color strip for hue. Saturation needs a reported hue.
  Changing color or white leaves brightness alone. An on/off-only light has no dimmer
  or color controls. In Glow, the fill follows the reported brightness. A missing level
  leaves it empty.
- **Climate.** Choose a mode or adjust a supported target. On a range tile, tap the center
  value to switch between heating and cooling. Use minus or plus to change the selected
  target. Wait for a fresh reading before adjusting the other one. Humidifiers and water
  heaters have their own controls. For fans, Screen Manager 0.4.135 can supply speed
  without direction, oscillation, presets or a step size. The card uses what it receives.
- **Covers and locks.** Position, slat tilt and motion are separate. The screen asks for
  confirmation on direct unlock and when opening an access cover identified by Home Assistant
  as `garage`, `garage_door`, `gate` or `door`. Verify the reported device class first. A title
  or icon cannot identify a safe action. A generic cover with a valid list of features can
  move on one touch. Scripts and manager actions can have effects beyond these checks.
  When asked to confirm, wait at least 600 milliseconds, then repeat the
  same action before four seconds have elapsed from the first tap. A faster repeat is
  ignored. This delay applies only to controls that ask for a second tap.
  A lock-only tile cannot unlock. An ordinary cover tile does not start moving just because you
  opened its card. Holding a lock for details only shows its state. The detail card cannot
  send an unlock, open a latch or collect a PIN.
- **Alarm panels.** Use a test panel with a disposable numeric code. The keypad sends codes
  over an encrypted ESPHome connection to Home Assistant 2025.12 or later. Check permission
  for direct actions first. Home Assistant can log the code if it blocks the action.
  A pending or triggered panel can open the keypad even from another page. Check the
  intended mode first. Tapping a mode that needs no code sends the action immediately. With
  automatic submission, choosing a mode can send a complete code already typed into the keypad.
  Changing the selected action or keypad settings clears unfinished input. A change in the
  keyed Home Assistant connection also clears the draft when the keypad next checks it.
- **Remote.** The activity and keypad controls follow the commands supplied for this remote.
  Only supported direction and volume keys repeat when held. Release or leave the card to stop.
- **Vacuum.** Tap the tile for the controls available in the current state. **Rooms** and
  **Options** open choices. For area cleaning, link the robot's segments to Home Assistant
  areas first. Pick rooms in order, check the numbers and use the clean button for that
  selection. Linked routines, cleaning mode and water settings need both permissions.
  Mop-only and automatic modes hide suction. Vacuum-only and automatic modes hide water.

A room list can work without a map. A still map needs a linked manager, an eligible Home
Assistant image or camera and the device's [Home Assistant connection](#drawn-the-home-assistant-token).
Screen Manager can deliver the map layout without a picture. The robot tile can't load
an uploaded floor plan or track the robot's position.

### Readings, time and planning

- **Sensors and helpers.** Sensors can show values, meters and graphs. Number helpers use
  their reported range and step. Decimal and percent conventions affect display only.
  A selector opens on the current choice where known and sends the actual option value.
- **Text.** On a supported plain-text helper, open the card and tap the pencil. Use **123**
  and **#+=** for symbols. Hold a letter, slide to an accent and lift. Move away to cancel.
  Held Backspace repeats. Losing the connection can discard an unsaved draft. Password
  helpers and those with missing or unknown modes stay masked and can't be edited.
  A template tile shows the result sent by Screen Manager. Long results can have more
  pages in the card.
- **Energy.** The diagram follows the reported routes. Dots advance on dashboard updates.
  The tile can show a summary when space or data is limited. Screen Manager can report
  zero for a missing power reading. Check the source sensor if a value looks wrong.
- **Timers.** Open the card to start an idle timer, pause or cancel a running one, or
  resume or cancel a paused one. The screen waits for a new reading after a change.
- **Weather and Sun.** Open the weather card and use the calendar and clock buttons to
  switch between daily and hourly forecasts when both are available. Screen Manager can
  send up to seven days and 48 hours. Use the arrows for more. Check the first weekday
  and the day shown after midnight. The forecast can start tomorrow. Rain amounts and
  percentages are separate. The Sun path shows progress from sunrise to sunset.
- **Calendar.** Use the view menu for upcoming events, Day, Week or Month. With several
  calendars you can hide individual sources. A crowded day can switch to a list. Private
  events show as busy without their title, place or notes. Check the last update before
  relying on availability. The calendar is read-only, including room displays. You can't
  book a room here.
- **Clock.** The information page includes local calendar progress and the age of the last
  valid time sample from Home Assistant. The device can still use another time source.
  Clock tile styles are independent of TECHO5's idle clock.

### Optional manager actions

These features need [**Tessera manager actions**](#tessera-action-permissions) and a
single Home Assistant address connected with an ESPHome encryption key. After a connection
or permission change, wait for Screen Manager to send a fresh layout. A saved copy alone
can't authorize these requests.

- Linked buttons and favorites can invoke the action configured in the manager.
- Tap a linked header reading to see its details without running the tile's normal tap action.
- A supported history card can request readings from Home Assistant's recorder. A switch
  or input boolean can keep its existing power control beside the graph. Energy tiles
  can request usage, generation, storage and device reports for different periods.
  A device-specific energy sensor shows that device's report.
- Selecting a compact calendar entry can request the full title, place and notes. No detail
  request is made for a private, hidden or ambiguous entry.
- Operating a group member, a console dial or a light's extra settings also needs direct
  actions and Home Assistant 2025.12 or later. Open a group member by its name. On a
  dimmable member the list slider runs from 1 to 100%. Use the separate power key for
  Off. A blind can offer position or movement on its row. Open its card for tilt.
- Light settings can include effects, selectors and numbers. Select a named choice and
  confirm it. Group members don't inherit the parent's extra controls. A preset can also
  change a linked setting. Check the name if several presets share the same brightness.

A warning by the page title means readings may be old even while Home Assistant is
connected. Wait for an update before relying on them. Event details, group members,
task data and section readings need fresh data after a restart.

### To-do lists

Task changes need [manager actions](#optional-manager-actions) and permission for each
operation on the list. A small tile may show only a count or a few items. Open the list
for the full controls the manager offers.

- Tap a check box to complete or reopen an item. Allow time for the list to
  update. **Add** opens the keyboard. A suggested name fills the draft. Tap **Add** to
  submit it, then keep typing to add another.
- Hold an item for **Rename** or **Remove**. Saving a rename replaces the whole title,
  including characters the screen didn't receive or couldn't display.
- To delete one item, choose **Remove**, check the title and tap **Delete**. A clipped
  title or two identical visible titles can prevent removal.
- To clear completed items, use the trash icon beside **Done**. Check the list and the
  count before tapping **Delete**. The count is the last reported total. **Home Assistant
  removes every item marked complete when it processes the request.** That includes items
  off screen and items completed since the count arrived.

Both kinds of removal require a current list and a separate confirmation. A swipe alone
can't delete anything. If the list refreshes, you may need to open the prompt again.

### Music on a Tessera page

For a full-page player choose **Name and status**. A supplied **Album cover** layout
uses the same full-page player. Current artwork comes through Home Assistant's media
proxy and needs the device's [Home Assistant connection](#drawn-the-home-assistant-token).
The track can still appear without the picture. A Watch player shows the playback state
unless you chose another second line.

With an ordinary tap and no controls specified, the full player offers playback and
volume where supported. TECHO5 honors an explicit `controls: none`, but Screen Manager
0.4.135 omits that field for both the default and **None**. For a read-only player, choose
[**View only**](#what-a-tap-does) and clear custom actions.

Power, mute, volume steps, seeking, shuffle, repeat and input selection depend on the
current player and need both [permissions](#tessera-action-permissions) and Home Assistant
2025.12 or later. Mute needs a reported mute state and keeps the volume reading. An off
or standby player can offer power and inputs without playback controls. **Source** changes
the player's input. Some integrations move playback when the source changes.

**Choosing music**

- **Home Assistant** is the folder button. It needs [manager actions](#optional-manager-actions).
  Tap a playable item to play it. For an album that also opens, use its arrow or hold
  the album to see tracks. Back retraces the folders. A label such as *2/3 · 1–10*
  means the first ten items of the second part. The browser uses icons when Screen
  Manager supplies an artwork reference without a usable image.
- **Music Assistant** is the playlist button. It opens the separate [music library](#music-library),
  which can show covers. Set it up under **Sound → Music Assistant** on the setup page.
  A player can also have its own favorites and speaker groups.

**Choosing speakers**

With manager actions on, the speaker button in the player heading or Home Assistant
folders opens Screen Manager's speaker list. Use short, distinct speaker names.
Use the arrows to page through the list. A slider changes only the speaker on its row.

- **Play** selects a destination and can move playback there, pausing the original player.
- **+** adds a speaker and can start music on the first speaker chosen for a library.
- **−** removes a speaker from the group.

When the manager follows another speaker, the player shows that speaker's track. The
manager can play a Home Assistant library selection there. The original player's direct
playback, volume, input and power controls stay hidden while following.

### Limits of the preview

TECHO5 uses its own fonts, icons and controls. The factory theme gives these pages a
neutral background. A theme or skin can change the type and colors. The screen can
arrange controls differently from the editor to keep them legible and reachable.

With the usual TECHO5 board identity, Screen Manager 0.4.135 can refuse camera, image
and geographic map tiles, including live pictures. The top bar doesn't report Wi-Fi,
link status or battery through Tessera. Tessera calls and screensavers are unavailable.
TECHO5 keeps its own alarm, notification, camera and idle screens.

The built-in plugin renderers are **World clock** and **Custom card**. Install the corresponding
plugin in Tessera to offer it in the editor. The device does not load third-party firmware
modules or arbitrary images from plugins.

Turn **Tessera screen** off to stop. The TECHO5 service restarts and stops offering the tessera device.
If Home Assistant still lists it as unavailable, delete it from the device's page.
