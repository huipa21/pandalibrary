# PandaLibrary user guide

PandaLibrary is a self-hosted ebook library. You run one server, then read and
organize your books from a web browser, an OPDS reading app, or KOReader.

Supported formats: EPUB, PDF, MOBI, AZW3, FB2, FBZ and CBZ. Which formats the
browser reader can open depends on your browser.

## Guides

| Guide | For | Covers |
|---|---|---|
| [Using PandaLibrary](./using-pandalibrary.md) | Everyone | Dashboard, browsing, book pages, the reader, wordbooks, offline reading, bookmarks, notes, collections, search, statistics, settings |
| [Reading apps and devices](./devices.md) | Everyone | OPDS apps and KOReader progress sync |
| [Administration](./administration.md) | Administrators | Adding books, the Bookheap, accounts, libraries and access, metadata providers, dictionaries, maintenance |

Installation, configuration, backups and upgrades are in the
[project README](../../README.md).

## What each part does

| Part | Where | What it does |
|---|---|---|
| Dashboard | Sidebar → **Dashboard** | Statistics home with **Overview**, **Reading**, **Books** and **Annotations** tabs; Overview adds reading and library summaries above the feeds you choose to show |
| All Books | `/books` (not a sidebar item) | Computed list of every book you can see, with filters and sorting |
| Favorites | Header → **Favorites** | Your special collection of favorite books |
| Wordbooks | Sidebar → **Others → Wordbooks** | Browse and search private notebook covers; collect text with dictionary snapshots and source context; import, export and archive |
| Trash | Sidebar → **Others → Trash** | Find deleted books, wordbooks and annotations, restore them or permanently delete them |
| Libraries | Sidebar → **Libraries** | Expand or collapse all available libraries; each book belongs to one library |
| Authors, Series, Tags | Book metadata links or catalog filters | Browse by author, series or tag |
| Book page | Open any book | Details, reading status, rating, reviews, collections, files, activity, book-scoped annotations and saved Words |
| Reader | **Read** on a book | Read in the browser and add highlights, passage comments and bookmarks |
| Bookmarks | Open a book in the reader | Saved reading positions for that book |
| Annotations | Sidebar → **Dashboard → Annotations** | Reviews, comments, highlights, inserted text and drawings in date order; consistent search results and direct navigation |
| Collections | Sidebar → **Collections** | Logical containers across libraries, with manual additions and independent automatic rules |
| Search | Header search | Find books by title, author or series |
| Statistics | Sidebar → **Dashboard → Reading, Books** | Monthly reading summary, daily reading time, habits, per-book and all-time catalog totals |
| Settings | Account menu → **Profile** | Profile, language (system default, English, or Chinese), app passwords for devices, and offline storage |
| Bookheap | Header → **Bookheap** icon (users who can upload) | Staging area for books that are not in a library yet, scoped to your uploads |
| Admin | Account menu → **Admin** (admins) | Accounts, libraries and access, imports, metadata providers, dictionaries, maintenance |
