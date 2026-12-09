# Using PandaLibrary

## Signing in and layout

Sign in with the account your administrator gave you. The header holds the
search box, language, theme (light or dark) and your account menu. Search is
only in the header; the sidebar has no Search entry. The sidebar holds
navigation, libraries and collections; on small screens it opens as a drawer from the
menu button. Select the PandaLibrary logo to return to the dashboard.

Clearing a header search with **✕** (or submitting an empty search) returns to
the page where you started, keeping its URL filters and scroll position. If you
opened a search link directly, clearing it returns to the dashboard.

The header, sidebar and main content keep the same width and position when
switching between pages with and without a vertical scrollbar.

## Administration

Accounts have a global role: **Administrator** or **Reader**. Administrators
manage server-wide settings and are implicit owners of every public library.
Administrators open **Account menu → Admin** to manage **Users**. There is no Overview tab.
Server CLI account commands are listed at the bottom of Users.

Choose a search category, enter text, and select **Search accounts** to search
all accounts, not just the loaded rows. An empty search shows all accounts.
The **#** column numbers the displayed rows; it is not the account ID.
Select individual checkboxes or use the header checkbox to select or clear all
loaded users. Loading more rows does not select them automatically.

Actions appear above the table when users are selected. **Edit** and
**Reset password** require one selected account. **Enable**, **Disable**,
**Revoke credentials**, and **Delete** support multiple accounts; Enable and
Disable apply only to accounts that need the change. Destructive operations
require confirmation. Bulk operations stop on the first failure and report
how many accounts were changed; completed changes are not rolled back.

**Uploads** handles book uploads and their processing history. **Backup**
creates and saves a single encrypted database-and-media `.tar.gz.age` archive on
the server. Enter a passphrase when creating it; the passphrase is not stored.
Download archives for safekeeping, or restore from a saved or uploaded archive,
entering the passphrase when prompted. Legacy `.tar.gz` backups remain
restorable. If you lose the passphrase, that backup cannot be recovered.
Restores are validated and staged first: restart the server to replace all
application data. The executable and deployment configuration are not replaced.
Before reconnecting, clear offline data on every client so old queued changes
cannot overwrite the restored state. Backup-era passwords, sessions and device
credentials return, including credentials revoked after the backup was created.

## Dashboard

The dashboard is your home page. It shows reading feeds such as Continue
Reading, Recently Added and Read, plus any collections you add.

To change it, use the **⋮** button next to **Dashboard** in the sidebar. Drag
sections to reorder them (or focus a section and press Alt+Up/Alt+Down), remove
one with its **×** button, and add a section from the last row with **+**. You
can also save an empty dashboard. Select **Save** to keep your changes or
**Close** to discard them. The layout is saved to your account. Collections are
available from the sidebar.

## Browsing books

Library, collection, author, series and tag pages list the books you can see.
The computed **All Books** page remains available at `/books`, but is no
longer a sidebar menu item. You can:

- switch between grid and list view with the view button;
- filter by author, series or tag and change the sort order;
- clear filters with the clear-filters button;
- select books to show the selection bar; on your private shelf, **Hide** them.

Hiding applies only to private-shelf books; public-library books cannot be
hidden. Hidden books are not deleted: while the shelf is locked they disappear
from your lists, search, downloads, statistics, collection contents and
dashboard sections for your account only. Unlock the private shelf with the eye
icon and your account password to see them again, then unhide them there.

Libraries and collections, including Favorites and Uncollected, use the same
left-aligned filters, sort and view controls. Use the sidebar to switch between them.

The server sets default cover size and spacing for phone, tablet, small-screen
desktop and large-screen desktop layouts. Administrators change them in
**Admin → Appearance**. Devices choose the matching default automatically by
screen width; use the cover button on a library page to override it on that
device or switch back to **Auto**. Cover size and spacing are no longer saved
separately for each library or collection.

Books without a cover automatically get a generated default cover showing the
title and authors, whatever the book's format. There is nothing to run: once a
real cover is added — from the book file, an upload or a metadata provider — it
replaces the default cover. Badges show each book's formats and your reading
status.

### Libraries

The **Libraries** section initially shows up to five libraries. If more are
available, use the arrow after the fifth library to show the rest; the arrow
at the end then collapses the list back to five. Select a library to browse
only its books. **All Libraries** opens the library cards, each showing
its visible book count.

Every catalog book belongs to exactly one library. A library is its physical
ownership boundary, while a collection is a logical grouping that can span
libraries. Adding a book to a collection never copies or moves it.

Use the **⋮** beside the library heading for **New Library** or **All Libraries**.
Creation opens a dialog with name, slug and icon selection. Open a library cover in
**All Libraries** to see its settings. Administrators create, edit and delete
libraries; a library owner or administrator manages editor and reader access.
Deletion opens an in-app confirmation dialog, never a browser popup.
The last library cannot be deleted; create another first. Select a destination
library to receive **all books**, then confirm.
The transfer and deletion are atomic: book IDs, files, ownership, visibility,
collections, and reading data are preserved. Library-visible books follow the
destination's access permissions; the deleted library's grants are not copied.
If the deleted library was the default, the destination becomes the default.
Cancel or press Escape to leave everything unchanged.
Other destructive actions and unsaved-change warnings also use in-app dialogs.
Save drafts before refreshing, closing the tab, or leaving the app: these actions
cannot wait for an in-app dialog, and the app does not request browser popups.
Readers can use **All Libraries** to return to the library cards.
Library actions live in this **⋮** menu, not in the Admin tabs.

The **Collections** heading opens all collections. Use its **⋮** menu to
create a collection or open **All Collections**. Collection covers open settings
(or read-only details); sidebar collection links open the books instead.
When choosing an icon for a library or collection, select the last button in
the icon row to show all 100 choices. Scroll the tray to see the rest, or
select the button again to collapse it.

### Private shelf

Every account has one private shelf. Its books are yours alone and remain
invisible to administrators. The upload icon on the shelf (**Upload to Private
Shelf**) opens the **Upload Books** dialog. Select one or more files at once,
watch each file's progress, read a failure reason, and retry the files that
failed. There is no separate single-file upload dialog. Each uploaded file is
imported into your private shelf automatically; add collections later from the
book's details.

Imports that cannot be queued, and imports that fail or turn out to be
duplicates, leave the file in the Private Bookheap with a reason. Staged files
count toward your private-shelf quota, as do books and files in the Trash. Use
**Staged Uploads** on the shelf to open the **Private Bookheap**, select a failed
item and choose **Assign…** to retry, or delete any staged item to free its
space. A duplicate cannot be imported again into the same private shelf, so
delete it instead. The **Add to Collections** dialog lists only your own
collections and has no library picker: assigned books are imported directly into
your private shelf. The shelf toolbar shows your book and size usage against the
limits.

If the private shelf is full, the app reports which limit was reached. Delete
books, empty the Trash, or remove staged items, then retry the upload or
assignment. Uploads into a public library do not count toward the private
quota, and an administrator's private shelf is exempt.

Only private-shelf books can be hidden. Select books to show the selection bar,
then **Hide**; hiding is personal and never affects a public-library book.
Hidden books stay on the private shelf and are not deleted.

To reveal them, select the eye icon (**Show Hidden Books**) and enter your
account password. The unlock lasts for the current browser session: the private
shelf, annotations, reading history and statistics, search results, collections
and their contents, dashboard sections, and annotation and notes exports show
hidden books and their data until you select the eye icon again (**Lock**) or
sign out. Locking hides them everywhere again, and the next session starts
locked.

OPDS uses an app password with no browser session, so it never exposes hidden
books. To download a hidden book through an OPDS app, unlock the shelf in the
browser and unhide the book first.

To publish a personal book, move it to a public library where you are an editor.
Move a public book you uploaded back to your private shelf to make it private
again. A move keeps the book, its files, annotations and reading data, and
clears any hidden state.

## Book pages

Opening a book shows four tabs:

| Tab | What it shows |
|---|---|
| **Details** | Description and metadata, your reading status and rating, collections, and reviews |
| **Files** | The book's files. Read, download or save a file for offline reading |
| **Activities** | Your reading progress, reading sessions and summary. You can add a session by hand |
| **Annotations** | Your reviews, comments, highlights, underlines, strikeouts, inserted text, drawings and images for this book only |

Reading statuses: Unread, Want to read, Reading, Re-reading, On hold, Read,
Skimmed and Abandoned.

Change your reading status beside the rating in the book header. Below the
cover, the full-width **Read** or **Resume** button opens the reader. The icons
under it download the book, toggle Favorites, add it to a collection, and move
it when you have permission. These borderless icons show a shaded square on
hover. A public-library book is visible only to members of that library, never
to anonymous visitors. A personal-shelf book is private to its owner, including
from administrators. Move a personal book to a public library where you are an
editor to publish it, or move a public book you uploaded back to your private
shelf to make it private again.

The book's **Library** is shown below **Collections**. Tags remain above the overview,
separate from the metadata card. Publication dates show only the date; file sizes
and added dates are in **Files**, and reading dates are in **Activities**.
Technical UUID identifiers are hidden on **Details** but remain stored.

In **Files**, the upper-left card shows the cover and title, with icons to move
the book when you have permission and add it to a collection. **Add file** is
also available there for administrators. The upper-right card shows file totals and
library/collection tags. Both rows use a wider left card and a narrower right
card on desktop, and stack on small screens. Files are grouped by reader with a
fixed format order; read, download and offline actions are in the file list. The selected-file card
shows file details, with a star toggle in its top-right corner to set or clear
the default file (administrators only). The star indicates the saved default
without adding a separate badge or success notification; the **Primary** badge
is unchanged. Moving a book moves all its files to the chosen library or private
shelf; its visibility follows its destination and existing collection
memberships are kept.

Administrators have a **Metadata** tab between **Details** and **Files** (the
pencil in the **Details** card opens it too). It shows the cover
beside one form with the existing metadata, including tags, genres, moods, age
and content ratings, series totals and, under **Provider metadata**, identifiers
and provider ratings. Fields are read-only until you select the **Edit** pencil
under the cover, which becomes **Save metadata**. The adjacent restore icon
undoes unsaved changes back to the state before editing; it is inactive after
saving. Direct edits do not require looking up metadata candidates. The
**Search metadata** icon beside restore searches providers with an editable ISBN, title and author and
shows a side-by-side comparison; use the buttons between each row's values to
copy a found value or restore the saved value before saving. A successful
provider save returns to the read-only **Metadata** tab.
See [editing book metadata](./administration.md#editing-book-metadata) for
combining results from different sources.

- **Unread** and **Want to read** are only for books you have not started.
  Saving positive reading progress automatically starts **Reading**. After
  starting, a book cannot return to either untouched status.
- **Reading** and **Re-reading** can be paused with **On hold**. Saving reading
  progress resumes the paused cycle. Active reading reaches **Read** automatically
  at 99% progress.
- **Read**, **Skimmed** and **Abandoned** end the current cycle and can switch
  directly between one another without adding another cycle. Marking **Read** or
  **Skimmed** sets progress to 100%; **Abandoned** keeps the saved position.
  Reading an ended cycle does not change its status automatically. Opening a
  **Read** or **Skimmed** book again saves your position so you can resume, but
  its progress stays at 100%. That reading time still counts toward your total
  time, sessions, active days and streaks. It doesn't change the finish date,
  the number of finished books or the reading pace, and the remaining-time
  estimate shows **Completed**. To resume an
  abandoned cycle and allow automatic completion, manually choose **Reading**.
- From any ended status, **Re-reading** archives that cycle and resets progress
  and the saved reading position to zero. Activities retains the previous
  cycle as **Read once**, including its final status, and starts the next cycle
  even before a reading session is recorded. Monthly stats count ended cycles
  (Read, Skimmed and Abandoned), not just unique books. Re-reading does not erase
  earlier cycles. The dashboard keeps previous Read/Skimmed cycles in **Read**
  and shows the new cycle in **Continue reading**, including at 0%.

**Reviews are public; comments and highlights are private.** Anyone who can see a
book can read its reviews. Your passage comments and highlights are only visible to you.

The back button returns to the list you came from. The **‹ ›** buttons, or the
`[` and `]` keys, move to the previous or next book in that list.

## Reader

Choose **Read** or **Resume** on a book to open it in the browser. Your
position is saved automatically and syncs across your devices.

All supported formats share a full-screen reader with a compact toolbar, reading
progress, sync status, close button and left sidebar. The app header and library
sidebar are hidden while reading. Online reading streams only the bytes it needs, so large PDFs can be opened
without waiting for a full download. **Save for offline** still downloads the
complete file for use without a connection.

The reader sidebar docks on wide screens and
overlays the book on smaller screens.

In EPUB, MOBI, AZW3, FB2, FBZ and CBZ readers you can:

- use **Contents** to jump to a chapter when the book provides a contents list;
- use **Zoom** to choose **Automatic**, **Actual size**, **Fit page**,
  or **Page width**. Use the minus/plus controls for manual zoom adjustments
  under **Automatic**, without choosing a preset percentage;
- open **Page display** to choose **Single page**, **Single page continuous**,
  **Split** or **Split continuous**;
- open **Format** to change ebook fonts, spacing and backgrounds. Changes save
  automatically for your account and this book, without affecting other books
  or readers. In CBZ comics, **Format** offers backgrounds without text controls;
- use **Rotate** to turn the view left or right. In these non-PDF formats,
  rotation lasts only for the current reader session and is not saved;
- open the **+** button to choose **Text**, **Draw** or **Image**, then click
  the place in the book where you want to add the item. The dropdown opens
  directly beneath the button in every reader;
- select text in EPUB, MOBI, AZW3, FB2 or FBZ to open the floating annotation
  toolbar: copy, highlight, underline, strike out, attach a comment or bookmark
  the passage. Use the colour arrows to choose highlight and line colours.
  **Look up** opens the dictionary for the selected word (see
  [Dictionary lookup](#dictionary-lookup));
- open **Annotations** to review saved marks, change their colours, attach or
  edit notes, or delete them. In CBZ comics, use **Highlight current page** to mark
  the current page from the top toolbar instead of selecting text;
- use the bookmark icon in the top toolbar to add or remove a bookmark for the
  current page, and open **Bookmarks** to review saved positions;
- use the previous/next buttons, arrow keys or position slider to navigate.

On narrow screens, these view menus move into **More view options**, like PDF
view menus. **Select** and **Hand** are PDF-only tools; ebooks use text selection
directly. The **+** insertion menu is shared by every reader.
Ebook zoom changes the page view independently of the font size in **Format**.
Continuous layouts let you scroll between pages; split layouts show pairs of
pages.

For EPUB, MOBI, AZW3, FB2, FBZ and PDF, open the magnifying-glass **Search**
tab in the left rail to search the book's text. Enter a query and press Enter.
Results show matching passages with highlighted search terms; select a result
to jump to that passage. Results are paginated, with 20 matches per page.
Use the previous/next match controls to move between occurrences, including
across result pages. Clear the search to remove its highlights.
Search runs locally in your browser and also works for downloaded books offline.
CBZ comics have no text search. PDF search uses the document's embedded text,
not the separately recognized text on scanned pages.

Reading time is recorded as sessions for your stats; idle time is not counted.

### Dictionary lookup

Select a word or short phrase in an EPUB, MOBI, AZW3, FB2, FBZ or PDF book and
choose **Look up** (magnifying glass) in the selection toolbar. A panel opens
next to the selection with matching dictionary entries: headword, reading or
pronunciation, part of speech, definitions and the dictionary that supplied them.

- **From** and **To** choose the languages. English, Chinese and Japanese are
  supported in every direction, including same-language definitions. Chinese
  is always shown in Simplified Chinese; Traditional Chinese selections are
  converted before lookup.
- The source language is detected from the selection: kana means Japanese,
  Latin letters mean English, and Chinese characters alone mean Chinese unless
  the book is Japanese. Change **From** if the guess is wrong. Your last **To**
  choice is remembered for each source language on this device.
- Inflected words find their dictionary form, for example *running* → *run*
  or 食べました → 食べる (marked **Base form**). When a longer selection has
  no entry, the longest word at its start is shown (marked **Partial match**).
- When Merriam-Webster is configured, English lookups can show the
  pronunciation with a play button for audio, and thesaurus entries list
  synonyms and antonyms.
- Only directions offered by the enabled dictionary providers can be chosen.
  Results from several dictionaries are combined, in the order set by the
  administrator; see
  [Administration: dictionaries](administration.md#dictionaries). If no
  provider is configured, no directions are available; if none can be reached,
  the dictionary is shown as unavailable.
  Selections are limited to 64 characters. Lookup needs a connection to the
  server and is not available offline.

### Wordbooks

Open **Others → Wordbooks** in the sidebar to manage your
private collections of words, phrases, sentences and longer passages. A default
wordbook is created automatically and always remains available.

Select text in a text or PDF reader and choose **Add to wordbook** in the
selection actions or reader toolbar. Selection actions open an icon-only
wordbook menu: the entry type is detected from the selection and can be
changed, and choosing an active wordbook saves the text there. Destination
wordbooks are ordered by last use, then by how often you use them. The reader
toolbar action saves directly to your default wordbook.
Every entry keeps the source book, file and reading position so **Read in context**
can reopen the original passage. Collecting requires a server connection; failures
are shown rather than reported as saved.

Words and phrases include snapshots of matching dictionary entries.
No configured or reachable dictionary, or match, is required to collect text. You can manually
edit the selected word or phrase and its definition without changing the dictionary.
Sentences and passages have a personal-note textarea, initially empty, for your
own notes.

Wordbooks appear as book-sized covers or a list, with the title centered on the
cover. The top-right badge shows the entry count; the bottom-right badge shows
the number of distinct source books beside a book icon. Cover size and spacing
follow the server's defaults for the current screen type, just as when browsing
books; use the cover button on a library page to override them on this device or
return to **Auto**.
Use the header category selector to search **Wordbook** names and descriptions,
or find wordbooks containing matching **Word & phrase** or **Sentence & passage**
entries. Sort wordbooks by **Most Recent** (last changed first), **Old - New**
(creation time, oldest first), **New - Old** (creation time, newest first),
**A - Z** or **Z - A**. The status dropdown to its right selects **All**,
**Active** (the default) or **Archived** wordbooks.
Inside a wordbook, use search, entry sorting and the list/grid toggle to browse
its entries. The heading shows its language, total entries and number of
distinct source books. Open an entry to see its details and use **Read in
context** to return to the original reading position.

Use the **+** button to open the creation dialog and enter a name, optional
language and description. Choose a preset cover color, keep the automatic generated cover,
or upload a JPEG, PNG or WebP image. Position and zoom the crop on the original
image to choose the visible area. Custom covers are cropped to the same 2:3
proportions as book covers and compressed to a 600-by-900 JPEG in your browser
before saving.
Wordbooks are private: only you can see them. Archive wordbooks to hide them from the normal
list, then select **Archived** or **All** in the status dropdown to find and restore them.
The default wordbook cannot be archived.

Open a wordbook and select the **Settings** gear after the list/grid toggle to
edit its name, description, language, meaning languages, and cover. For example,
an English wordbook can show English–English and English–Chinese meanings together.
Selecting no meaning languages uses the wordbook's language; leaving both
unspecified shows the available dictionary meanings.

Entry cards and list items are white, four-row previews: one row of truncated
text, one row of part of speech and pronunciation, and at most two meaning
rows. Select an entry to view its full text, related meanings, notes, and source.
When no pronunciation text is available, the speaker uses browser speech
support and reports when playback is unavailable.

The **Delete wordbook** toolbar icon opens a confirmation with two choices:
put the wordbook and its entries in Trash, or move every entry into another
active wordbook before putting the empty wordbook in Trash. The last wordbook
cannot be deleted. Deleting the default transfers that role
to another wordbook (the merge target, if supplied); a restored former default
does not reclaim the role. If only archived wordbooks remain, the replacement
default is unarchived. Restoring a deleted wordbook does not undo a merge.

API clients can set `meaning_languages: ["zh", "ja"]` on creation or editing
(`POST /api/v1/wordbooks`, `PATCH /api/v1/wordbooks/{id}`). The array accepts
up to 20 BCP 47 tags, trims whitespace, and removes case-insensitive duplicates.
An empty array clears the preference; omitting it preserves the saved selection
on editing. Responses include this array and the legacy `meaning_language`
string (the first selected language, or `""`). Legacy string-only writes remain
supported and replace the selection with one language, or clear it with `""`.
When both fields are supplied, the array takes precedence. Existing saved
single-language preferences are migrated without losing data.

Wordbook cover colors accept the original navy, forest, ochre, khaki, rust,
taupe, burgundy, and slate-teal palettes plus crimson, coral, orange, amber,
olive, emerald, turquoise, sky, cobalt, violet, plum, and charcoal; `""` selects
the automatic palette. `cover_image` accepts `""` or a standard-base64 JPEG
data URL containing a complete 600×900 image of at most 600 KiB decoded.
The settings JSON request remains limited to 1 MiB, which fits a maximum-sized
image plus the bounded metadata fields.
After upgrading, rebuild and restart the backend together with the frontend:
an older backend rejects newer settings fields as an invalid JSON request body.

Send `{"merge_into_id": id}` to the delete endpoint to merge entries. Dictionary snapshots created by
lookup include their `from` and `to` languages; older snapshots may not have them.

Each book's **Words** tab shows a compact list of its saved words, phrases,
sentences and passages from your wordbooks, with links back to their
wordbooks and original reading positions.

Open the **Import JSON / Export JSON** toolbar icon between Settings and Delete
to choose an action. Use **Export JSON** to download one wordbook, including dictionary snapshots,
manual definitions, notes and source positions. **Import JSON** imports a
PandaLibrary wordbook export into the selected wordbook. Imported entries get new
IDs; their dates and source information are retained, but opening the original
book still requires access to that book and file on this server. Each import is
limited to 16 MiB and 10,000 entries; split larger exports into smaller JSON
documents with the same version and wordbook header. Invalid imports are rejected
without adding partial entries.

### PDF reader

PDFs fill the screen below a compact toolbar, without the app header or
library sidebar. Progress shows two decimal places (for example, **10.05%**), while
saved positions retain the page and your scroll position within it. Type a page
number in the counter to jump there. Use Zoom, Page display, Format and Rotate to
adjust the view; below 640 px these menus are inside **More view options**.
New books start in continuous mode with Automatic zoom unless you have saved
a different PDF default.

Some PDFs contain invalid embedded TrueType font hinting (`TT: undefined
function`). The PDF renderer discards these invalid instructions automatically.
The reader quiets recoverable PDF diagnostics while still
reporting load and rendering failures; the original PDF is not modified.

**Page display** contains four layouts and the scanned-text recognition switch.
Split layouts pair pages 1–2, 3–4, and so on; there is no separate-cover option.
**Format**, immediately to its right, offers ten page backgrounds: White,
Cream, Sepia, Eye-care green, Wood, Gray, Sky, Blush, Night and Black. PDF font
controls are unavailable because PDF text cannot reflow. Night and Black
invert the page, including images, while light backgrounds tint the paper
without changing the ink. Old Dark settings open as Night.

View changes save automatically after one second. Layout, background and zoom
presets also become defaults for other PDFs; rotation and free
numeric zoom apply only to the current book. Ctrl/Command plus the mouse wheel,
trackpad pinch and two-finger touch pinch zoom around the pointer or midpoint.
One-finger touch scrolling stays native.

Use the arrow keys, Page Up/Down, or Space/Shift+Space to turn pages (or scroll
one viewport in continuous mode). Home/End jump to the first/last page.
Ctrl/Command `+`, `-`, and `0` zoom in, out, and Automatic. `R`/Shift+`R`
rotate right/left. `V`, `H`, and `I` select the Select, Hand, and Insert tools;
Escape leaves Insert. Hand mode pans with a mouse drag. Tool shortcuts are
inactive in editable fields and open menus.

Existing highlights remain visible, and links to saved highlights
or bookmarks still open at their saved positions.

In **Select** mode, select text to open the floating actions: Copy, Highlight,
Underline, Strikeout, Comment and Bookmark. The arrow beside Highlight opens
the colour palette and applies the chosen colour; the main Highlight button
uses your last highlight colour. The arrow after Underline and Strikeout
chooses their shared line colour without creating a mark. Both palettes offer
16 presets and a custom colour picker. Highlights start yellow, and lines start
black; each family remembers its last colour on this device. Selecting text
across pages creates a separate mark on each page. Click a mark to change its
colour or style, add or edit its comment, copy its text, or delete it. On a
dark reader background, very dark lines are displayed lighter for visibility
without changing their saved colour. In every reader, comments open in a
sticky-note window with a plain-text field, not a Markdown editor or preview.
Choose **Save note** to save the comment in **Annotations**. A small note icon
beside the passage opens its comment again.
Bookmarks made from selected text use that text as their initial label; you can
rename them in the reader's **Bookmarks** tab.

The borderless **X** saves progress and reading time before returning to the
book's details. If saving fails, retry the unsaved changes or explicitly
choose to leave without saving. A coloured status dot indicates offline,
pending or failed sync, or a settings-save warning; open it for details and a
retry action when synchronization is available. Non-PDF save notifications use
a separate footer instead of covering the book or sidebar. If a change is saved
on this device but cannot sync, it remains queued and the status details explain
the failure.

The PDF reader's left rail has five tabs. Select an active tab again, or use
**Collapse sidebar**, to close the panel. Its open state and selected tab are
remembered on this device. On wide screens the panel sits beside the page; on
narrow screens it overlays the page and closes with Escape when focus is in
the sidebar, or with a page click.

- **Contents** shows the PDF's table of contents. Select a section to jump
  there; the current section is marked.
- **Pages** shows page thumbnails. Select one to jump to that page; the
  current page or spread is outlined.
- **Search** finds text throughout the PDF and lists matching passages.
- **Annotations** lists highlights, underlines, strikeouts and inserted text,
  drawings and images together. Search the list, select an entry to jump to it,
  or expand it to see its full content and comments. All reader formats use
  this compact list style, with an **Edit** button immediately before **Delete**.
  The Delete button asks
  for confirmation; a deleted item can be restored with **Undo** for eight
  seconds. Entries from other files are listed separately and are read-only.
  Add or edit a comment by expanding a mark. Create passage marks and comments
  with the floating selection toolbar; the sidebar reflects those changes
  without duplicating creation controls.
- **Bookmarks** lists saved positions. Click an entry to jump there, or use its
  Edit and Delete icons. The bookmark icon in the top toolbar adds or removes a
  bookmark for the current page.

Changes are saved on this device while offline and sync when connected.

Scanned PDF pages (pages that are images with little or no text) are recognized
in your browser so you can select and copy their text. Recognition supports
English and Simplified Chinese. While a page is processed, the toolbar shows its
progress and offers a retry if recognition fails. On narrow screens the status
uses a compact **OCR** indicator; on the smallest screens it appears just below
the toolbar. Page images are never uploaded.
Results are saved on this device, so reopening the book does not run recognition
again. Signing out clears them. Turn recognition off in the layout menu; this
device remembers the choice. OCR models are downloaded from your PandaLibrary
server on first use, not from an external service. Let recognition complete
while online before relying on OCR offline; browser storage eviction may
require downloading the models again. Large image-heavy PDFs can use
substantial device memory, especially during OCR.

### Inserting items

In any reader, open **+**, choose **Text**, **Draw** or **Image**, then click a
point on the page to place it. In PDFs, `I` also opens the insertion menu.
Press Escape to cancel placement.

- **Text:** type a note, choose its size and colour, then click Done, click
  outside the editor, or press Ctrl+Enter or Escape to save. Empty notes are
  discarded.
- **Draw:** draw with a mouse, pen or touch on that page. Choose a colour and
  line width; Undo removes the last stroke and Done saves the drawing.
  Escape offers to discard an unfinished drawing.
- **Image:** choose a PNG, JPEG or WebP file. Attaching a new image needs a
  connection; images already cached on the device remain available offline.

In PDFs, in Select or Insert mode, click an item to select it. Drag the selection
frame to move it; images have corner handles that preserve their aspect ratio.
Double-click text to edit it. Arrow keys move a selected item by 0.5% of the
page (5% with Shift). Delete, Backspace or the Delete button removes an item;
Undo restores it for six seconds. Hand mode does not select or drag items.
Inserts are private, sync like other annotations, and never modify the shared
book file.

## Offline reading

Install PandaLibrary as an app (PWA) from a supported browser. On a book's
**Files** tab, choose **Save for offline** to keep a copy on the device.

While offline you can read saved books. Your progress, highlights, notes and
bookmarks are kept and synced when you reconnect. If the same item changed on
two devices, the latest change wins. Manage offline storage in Settings.
Previously saved changes that match the server are reconciled automatically.
If a conflict or rejection remains, choose **Review changes** to see the
affected book when available and any server reason; retry or discard a change
only after reviewing it.
Text and drawings can also be added offline. Adding a new image needs
a connection; an existing image is available offline only after it has been
viewed and cached on that device. Scanned-page recognition needs the relevant
OCR models to have been downloaded beforehand.

## Bookmarks

Bookmarks stay with their book. All reader formats use the **Bookmarks** tab in
the left rail. Each entry shows its date and time, reading progress, and Edit and
Delete icons on the first row. The second row previews the selected text, or the
opening text of the bookmarked page, truncated to one line. Click the entry to
jump to its saved position; Edit and Delete act without jumping.

Use the bookmark icon in the top toolbar to bookmark the current page immediately.
Its active state indicates that the page is bookmarked; select it again to remove
that bookmark. When text is selected, it becomes the bookmark's initial label.
For pages without text, such as comic pages, a page label is used instead.
A bookmark can be opened only in its original file. Older links to the former
Bookmarks page now open **All Books**.

## Annotations, reviews and comments

The **Annotations** page lists your reviews, passage comments, highlights
(including underline and strikeout), inserted text, drawings and images
in newest-first order, with a small cover for each book. Reviews are also
available on the book's **Details** tab. Comments stay attached to their passages.

Standalone book notes are no longer shown, searched or exported. Existing records
are retained in the database and backups.

Use the search bar at the top to search your own reviews, comments,
highlights and inserted text, including short Chinese keywords such as “扣子”.
Use the **All** dropdown beside the search input to choose an annotation type.
The dropdown and search input are separate controls with green focus outlines,
as are the controls in the Bookheap dialog that administrators open from the
header; Bookheap's status dropdown has no visible **Status** heading.
The type filter works with or without a search and is preserved in the page URL.
The green magnifier searches. After a search the same button becomes **✕**, as in the
header search; select it to clear the search while keeping the selected type. Every
search box in PandaLibrary (the Bookheap dialog, highlights, shelves, languages
and the reader's annotation list) uses this same magnifier/✕ button, and all
search boxes, dropdowns and toolbar buttons share one height.
The number immediately after **Your annotations** counts the entries currently
displayed, updating with filters, searches and **Show more**.
The **Annotations** sidebar badge counts all your visible annotations, independent
of these filters and shows zero when empty. The **Bookheap** badge on the header
icon counts all indexed items, across statuses, and is hidden while the heap is
empty.
Drawings have previews but no searchable text; images also appear in the full feed.
The full list and search results use the same cover, title, preview and colored
category tags. Passage notes are labeled **Comment**, matching the reader toolbar.
Click anywhere on an entry to open its destination: reviews open the book's
review section; comments and marks jump to their passage; inserted text,
drawings and images jump to their position in the reader.
If the annotations API is unavailable after updating the frontend, restart or update the
backend too.
There is no export panel on the Annotations page. Use the book's **Annotations**
tab to export that book's annotations.
The book's **Annotations** tab offers the same annotation types as the sidebar
page, scoped to this book. Filter by type or search text and notes; highlights
and their attached comments retain the chapter view and colour/style filters.
Reviews require a connection; saved reader annotations remain available offline.
Older highlights retain the normal highlight style. Exports label underline and strikeout marks and include
inserted text, drawings and images with their page numbers (images are listed,
not embedded). Oversized exports fail rather than silently dropping items.

## Collections

Use the **Collections** section in the sidebar to browse collections across
all libraries. Its **⋮** menu creates or manages collections. Existing shelves
are preserved as collections; older `/shelves` links and API routes still work.
To edit a collection, manage its rules, or add and remove books, choose
**All Collections** from the **⋮** menu beside **Collections**, then open the
collection's cover. Choose **Back to books** to return to browsing.

- **Favorites** is a special collection under **Home** in the sidebar, not in the
  collection list. It is created for you and cannot be renamed or deleted.
  Use the star beside Download on a book page to add or remove a favorite.
- Add books manually, automatically with rules, or both in the same collection.
- Rules can match title, author, series, tag, language, format or reading status.
  Each named rule has its own all/any conditions and works independently:
  a book matching any rule appears in the collection.
- Removing a rule asks whether to remove its matching books or retain them
  as manually added books. Removing rule-mapped books does not remove manual
  additions or books still matched by another rule, and never deletes books
  from their libraries.

Collections are always private to their owner; shared collections are not
supported. Collections never bypass book visibility or library access restrictions.

For API clients, the existing `/api/v1/shelves` endpoints remain supported.
The collection and system-collection book endpoints accept `author_id`,
`series_id`, `tag_id` and `sort` (`title`, `added` or `series`); series sorting
requires `series_id`. Without these options, existing manual ordering and cursor
behavior remain unchanged. `library_id` can additionally scope either mode.
Collection metadata includes `rule_groups`, an array of
`{id, name, rules: {match: "all" | "any", conditions}}`. Conditions retain the
existing `{field, op, value}` shape. Creating or patching a collection accepts
`rule_groups`; a patch replaces the complete array. Group IDs are stable:
editing a group's conditions updates its live matches immediately.

When deleting group IDs, send `remove_rule_books: true` to stop including their
rule-only matches, or `false` (the default) to retain their currently
actor-visible matches as manual membership. Other groups and existing manual
membership are unaffected. `PUT /api/v1/shelves/{id}/books/{bookID}` adds manual
membership even when rules exist. The corresponding `DELETE` removes only
manual membership; a book still matched by a rule remains in the collection.
These operations never delete the library's book or file.

## Search

Search finds books by title, author or series. Type in the search box in the
header and press Enter or the magnifier button. After a search, the button
becomes **✕**; select it to clear the search. Changing the text brings the
magnifier back so you can search again.

Search works with Chinese and other languages that do not use spaces, and with
short queries such as two-character titles.

## Trash

Open **Others → Trash** to find deleted books, wordbooks and annotations.
Use the filter and search field to narrow the list. Each item has actions to
restore it or delete it permanently. Enable multi-select to select several
items and restore or permanently delete them together. Deleted books are
available to administrators; private wordbooks and annotations are available
to their owners. Reviews removed by a moderator are available only to
administrators. A review cannot be restored while a newer review by the same
author exists for that book.

## Statistics

The sidebar groups **Books**, **Reading** and **History** under **Statistics**.
**Books** shows all-time statistics for the catalog you can access, in responsive
cards: books added by month (with counts), a publication-year area timeline,
a genre treemap, language and format pies, page-count bars, and the top 20
authors, largest books and books with the most pages. Largest books are ranked
by the combined size of their accessible files; page counts use book metadata.
Hover or focus a language slice or page-count bar for its count and percentage;
click a format slice to keep its count and percentage visible. Missing language,
publication-year and page-count metadata is shown as unknown. Genres use catalog
tags; untagged books do not appear in the treemap. Books with multiple tags or
formats can appear in more than one category. Distribution percentages use the
total number of accessible books. Addition months follow your browser's time zone.
On wider screens, additions and languages share the first row, and publication
years and formats share the next. Each timeline occupies two-thirds of its row
and its pie chart one-third; genres and page counts share an equal-width row.
Publication counts are grouped into regular, adaptive calendar intervals
(such as 10, 20 or 50 years), labeled by their starting year and including empty
intervals, so even sparse publication dates retain their chronological gaps.

**Reading** has independent scrollable **Year** selectors for its chart cards:

- **Reading Heatmap** shows the full calendar year, including leap days, with
  Monday-first weeks. Its bottom summary shows active reading days, total hours,
  average hours per active reading day, distinct Read books, and distinct Read
  or Reading books. Read counts use completions in the selected year; the combined
  count also includes books with reading activity in that year whose status is
  Read or Reading. Skimmed and Abandoned books do not count as Read.
- **Weekdays** and **Hours** are separate cards, side by side on wider screens,
  each with year and month selectors together in the top row; month options use
  abbreviated names, with **All** selecting the full year. Vertical bars
  show Monday through Sunday, and circular bars show the 24 hourly time ranges
  around a small hollow center, with labels 1 through 24 on the outside (midnight is 24,
  and single-digit hours have no leading zero).
  Reading time is assigned to the session's local start day and hour, matching
  the heatmap and history.
- **Reading Completion Race** shows a colored progress line for each book,
  with book-title links in the legend and exact values on hover or keyboard focus.
  The axes show days since the book's first recorded session and reading progress.
  Only actual session observations are plotted; missing progress is not estimated.
  Duration summaries retain the count, average, median, fastest and slowest days.
  Each book appears once using its latest Read completion in the selected year,
  including completed earlier reading cycles. Valid start and finish dates are
  required for durations; same-day completion is 0 days.

Dates and hours follow your browser's time zone. Charts include expandable data
tables that omit empty, zero-value entries; same-day book completions remain
valid data. The heatmap itself still shows the full calendar. The combined
date-range reading view, including sessions, streaks, ended
reading cycles per month and time per book, remains at `/stats`.

**History** shows a newest-first waterfall for the selected year, separated by
month. Each row includes the date, cover, title, author and reading cycle.
Sessions for the same book, cycle and local date are combined. The last row of
each complete day shows that day's total time and session count. Month headings
show distinct books, sessions and total time; durations use `123 h 04 m`.
Days follow your browser's time zone, with sessions assigned to their start date.

History loads 50 rows at a time and requests the next page as you scroll; **Load
more history** is also available. Requested pages are cached locally for your
account for five minutes. The history container's header includes a scrollable
**Year** selector and **Search history** field. Selecting a year updates both the
history and summary. Search matches book titles and authors, ignoring case, and
loads remaining pages to search the entire selected year. Clear the search to
restore all rows. Filtered rows show individual reading time and session counts
rather than day totals. The right-hand yearly summary always covers the
whole year, not just loaded rows: totals, monthly time and book counts, the busiest
day, longest session and the book with the most sessions. On narrow screens the
summary appears below the waterfall.

## Settings

Open Settings from **Account menu → Profile**.

- **Profile:** display name and language. The app follows your browser or system language by default; choose English or Chinese to override it, or use **Use browser language** to follow the system again.
- **App passwords:** passwords for reading apps and devices. See
  [Reading apps and devices](./devices.md).
- **Offline storage:** see and remove books saved on this device.
