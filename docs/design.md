# Designing Lex

People open Lex to watch something. Make the next action easy to find and keep it in place while artwork, metadata and server responses arrive. A person maintaining the server should know who a change affects before making it.

## Decide what happens by default

- Start with the common task on a fresh account. Describe what happens on first use, on return and on another device.
- Prefer an action at the point of need, but keep a choice for the whole account out of single pages: it belongs in the account menu and Settings. Reveal one episode without turning off spoiler protection for every show.
- Add a preference when people repeatedly want different outcomes. Put the control or a direct link beside the behavior. Include the same preference in Settings search.
- Choose opt-in for new behavior that interrupts watching, exposes private information, spends significant server resources or changes another person's experience. Never start an install or restart just because an update exists.
- For reversible conveniences, consider an opt-out only when the benefit is clear on first use and stopping it takes one obvious action. Explain the decision in the PR.
- Keep existing choices through upgrades. Test missing, false, zero and empty values separately. A saved zero can mean unlimited.
- Decide whether a choice belongs to a title, browser, account or server. Tell people when that scope could surprise them. Use the same stored value everywhere the control appears.
- Keep temporary exceptions temporary. Canceling one countdown should leave the autoplay preference alone.

## Settings and maintenance

- Use a verb for an action and a noun for a value. Write switches so the checked state reads naturally, such as “Hide spoilers”.
- Align related controls in one column. Let the label activate its control. Keep help, links and secondary actions independent of that hit area.
- Apply reversible personal preferences immediately. Group server edits behind Save changes and preserve the draft through errors. Keep immediate actions outside the form.
- Keep units and consequential exceptions visible. A retention field should explain what zero does and when deletion happens.
- Search by the terms a viewer would use. Land on the actual input or action. For a locked control, show why it is unavailable and how to change that.
- For a contextual link, use the existing Settings index and reveal behavior. For example, the episode guide links directly to “Show missing episodes”.
- Ask for confirmation before disruption or data loss. Name the affected people and the consequence. Use the action verb on the confirmation button and let Escape cancel.
- Disable conflicting actions while a request runs. Keep the busy control in place. Give a timeout a recovery path. Verify completion before claiming success.

## Titles and episodes

- Use the full width, with the same outer edge as Home and the top bar. A narrow centered column leaves blank sides on wide displays. Keep headings, facts and paragraphs aligned to the start. Align poster, season navigation, episodes and shelf headings to that edge. Lay episodes out in columns when they fit, so a row never stretches across the screen.
- Show the whole backdrop beside the text, from below the top bar. Use a neutral fade only where text needs contrast. Check both themes with bright art, dark art and no art.
- Keep summaries around 60–75 characters per line. Wrap long titles and allow actions to reflow. Avoid empty columns and fixed heights that leave gaps below short titles.
- Show the title, useful viewing facts and Play or Resume first. Keep technical file details below the synopsis. Reserve space for late compatibility answers so Play stays put.
- Keep the episode identity and navigation usable when spoilers are hidden. Check titles, thumbnails, accessible names and adjacent episode links for leaks.

## Text and visual hierarchy

- Use sentence case. Keep proper names and technical abbreviations such as HDR. Skip uppercase eyebrows, decorative numbering and subtitles that repeat the heading.
- Use spacing and type weight before adding containers. Group related rows with a fine rule. Avoid cards inside cards, ornamental icons and tinted icon tiles.
- Use plain text for facts. Reserve an outline for a recognized rating or a control that opens details. Avoid rows of pills, stacked success labels, glowing dots and pulsing indicators.
- Show status only when backed by real data and useful for a decision. State what changed in words. Never rely on color alone.
- Keep warnings and required constraints in view. Move optional explanations to help. Remove instructions that simply narrate the button.
- Use existing theme colors and motion durations. Start spacing at multiples of four pixels. Avoid glows, decorative gradients, success bounces and blanket transitions.

## The Android apps

The phone and the TV follow the same few measures, so that a thing looks and is called the same on both. `android/tools/check-design.py` runs in CI and says where something else is used.

- **Distances** are steps of 4 dp: 4 between lines that belong together, 8 between an icon and its word, 12 between things side by side, 16 or 24 between groups, 32 between sections. The free edge is 16 on a phone, and 48 at the sides and 24 at the top on a TV, on every page.
- **Corners** are 12 for anything to look at or press, and 24 for the sheets and cards that hold those. With 12 of padding, inner and outer corners run along with each other. 8 is for small pictures, and a full round for marks on artwork.
- **Icons** are Lucide, in `android/core/src/main/res/drawable`, added with `android/tools/icons.py`. Never type a character such as a tick or a star as an icon: many TVs draw it as an emoji. In a list of actions every row has an icon, so that the words line up.
- **Amber** is for the one thing to do on a page, for how far someone got, and for what is chosen or on. White is focus on a TV, and nothing else.
- **What something does shows before anyone tries it.** A tick means chosen, a switch means on or off, a chevron means there is more behind it. One of several is filled and the others are plain. Don't dim what can be chosen: dim means it can't be.
- **Something that lies over a page** is a card, with the page still visible behind it.
- **Words** are the phone's: Start over, Mark as watched, Only unwatched, 7.5/10.

## Interaction review before merge

- Try mouse, keyboard and touch. Aim for 44 CSS pixels on touch. Check adjacent targets for overlap and preserve a visible, unclipped focus ring.
- Show short help on hover and keyboard focus. Allow moving onto it, tapping it, pressing Escape and tapping outside. Reading help must never change the setting. Use a disclosure for interactive content.
- Try double activation, slow responses, disconnect, failed save, cancel and retry. Verify that focus returns to a useful control and an error is announced once.
- Check narrow phones, tablets, a wide desktop, zoom, both themes and reduced motion. Confirm that only intentional horizontal lists scroll sideways.
- Exercise the fresh default and the saved alternative. Verify the path back from the feature and check that a non-admin cannot reach admin actions.
- Include the states and widths actually checked in the PR. Flag untested hardware or live actions explicitly.

Further reading includes [Vercel’s interface review checklist](https://github.com/vercel-labs/web-interface-guidelines/blob/main/command.md), [W3C guidance on hover and focus](https://www.w3.org/WAI/WCAG22/Understanding/content-on-hover-or-focus.html) and [Impeccable’s UI audit and polish tools](https://github.com/pbakaus/impeccable).
