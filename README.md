# PDC & Cheque Register with Deposit Scheduler

Part of **Open MSME**, free tools for micro and small businesses in India and the Philippines: <https://sreenivas-sadhu-prabhakara.github.io/openmsme/>

A single-binary, offline register of every post-dated cheque a business has **received** and **issued**. It lays out a deposit calendar, warns before one of your own cheques would overdraw an account, tracks clearance and bounces, and on a bounce pre-fills the **section 138 (India)** or **BP 22 (Philippines)** notice timeline and a hand-off sheet for your advocate or lawyer.

It serves a small web interface on `127.0.0.1`, keeps everything in one local JSON file, and makes no outbound connection of any kind. It never sends a notice and never files anything.

## What it does

- **Append-only register.** Each cheque (party, bank, branch, cheque number, amount in paise or centavos, the date written on it, your account) and everything that happens to it: deposited, cleared, bounced, notice sent or attempted, notice received, paid after the bounce, replaced/cancelled/stopped/returned, handed off. There is no edit and no delete route. A mistake is put right by a *correct* entry (shown beside the original, with what changed) or a *void* entry naming the entry made in error, with a reason. Status is derived by replaying entries in the order they happened, never stored. The interface has no edit path, but the data file is plain JSON that anyone with access to it can alter; the tool does not detect a changed entry (no hash chain), only a renumbered, cut-off or inconsistent file. Each entry carries the machine's write time and, separately, the day you say it happened; future-dated events are refused.
- **Deposit calendar.** Received cheques appear from the date on them, never earlier. Anything past its date and not deposited, deposited with no result, or bounced and unsettled stays at the top until an entry says what happened. India: last day by cheque validity (default 3 months). Philippines: day 90 (BP 22 best-evidence date) and day 180 (stale, banking practice).
- **"Will it bounce?"** For each account: your latest recorded balance, minus every issued cheque not marked cleared, on the day it can first be presented (no float, since Indian clearing became continuous on 4 October 2025). Debits go before credits on the same day. Received cheques count only once cleared; a separate *hopeful* column adds the uncleared ones. No balance means **not checked**. A stale balance is flagged. Account names typed differently ("Current A/c", "current a/c") are merged and every spelling is shown.
- **Bounce timeline.** India (payee): notice by memo + 30 days; drawer pays within 15 days of receipt; complaint from the next day; complaint by one calendar month after the 15 days end. Before a delivery date is recorded, it assumes delivery on the day sent, the earliest possible, so real dates can only be later: the "file by" date is then on the safe side, and the "can be filed from" date is marked as possibly too early until the delivery is recorded. Philippines (payee): presented by day 90 or not (and what that does and does not mean), a log of every notice attempt with personal-service-first and sworn-statement checks, and five banking days from proven receipt around the holidays you list. Drawer-side timelines for your own bounced cheques too.
- **Hand-off sheet**, printable, with every fact and date. For India it points to the [Section 138 case tracker](https://sreenivas-sadhu-prabhakara.github.io/cheque-bounce-s-138-case/) (Open MSME), which does not import it.
- **CSV export** of the register with derived status, in this tool's own working layout (not any prescribed register).

## Who it's for

B2B micro and small businesses that still receive and issue post-dated cheques: traders, distributors, contractors, and whoever keeps their cheque drawer.

## The rules it implements

Every figure lives in one file, `internal/pdc/params.go`, is editable in the interface, and is shown **unverified** there until the operator ticks that they have checked it. Until every figure a timeline uses is ticked, the timeline and hand-off sheet are stamped **DRAFT**. Each bounce stores a copy of the figures in force when it was recorded; if the settings later differ, the timeline names the difference, and a *refigure* entry re-reads it under the current figures.

| Rule | Figure used | Source (read on) | Status |
|---|---|---|---|
| NI Act 1881 s.138 proviso (b): written demand within 30 days of the bank's information of return | 30 days, counted from the return memo date | <https://www.scconline.com/blog/?p=366851> (22 Dec 2026, law publisher's guide; official Act would not open) | confirmed by a second reader |
| NI Act s.138 proviso (c): drawer pays within 15 days of receipt of notice | 15 days | same (22 Dec 2026) | confirmed by a second reader |
| NI Act s.142(1)(b): complaint within one month of the cause of action | 1 calendar month after the 15 days end (the earlier reading) | same (22 Dec 2026) | confirmed by a second reader |
| Cheque validity for presentation: RBI circular DBOD.AML BC.No.47/14.01.001/2011-12 of 4 Nov 2011, banks do not pay a cheque presented more than three months after its date (from 1 Apr 2012) | 3 months from the cheque date | <https://www.rbi.org.in/Scripts/NotificationUser.aspx?Id=6805> (found 29 Dec 2026; later changes not checked) | **check current rules** |
| Supreme Court, Sanjabij Tari v. Kishore S. Borcar (2025): synopsis with the complaint; summons by e-mail and WhatsApp | text note only | <https://www.indialaw.in/md/blog/criminal/sc-issues-guidelines-on-cheque-bounce-cash-loan-cases/>, <https://www.maheshwariandco.com/blog/section-138-ni-act-new-guidelines-by-sc/> (22 Dec 2026) | confirmed by a second reader |
| India Post: Registered Post merged into Speed Post | from 1 Sep 2025; notice modes list Speed Post | <https://www.scconline.com/blog/post/2025/08/05/india-post-to-discontinue-registered-post-september-1/> (22 Dec 2026) | confirmed by a second reader |
| RBI Cheque Truncation System continuous clearing, phase 1 | debit on the cheque date; funds lead time default 0 days | <https://bankofmaharashtra.bank.in/writereaddata/documentlibrary/5774ae10-852f-4df3-9fff-c11cbc6a58b5.pdf> (22 Dec 2026). Phase 2 (3-hour confirmation) postponed until further notice by RBI on 24 Dec 2025: <https://www.business-standard.com/finance/news/implementation-of-cheque-clearing-phase-2-postponed-until-further-notice-rbi-125122401018_1.html>. The tool promises no 3-hour result. | phase 2 status in 2026 not confirmed |
| BP Blg. 22 (1979) s.2: presented within 90 days of the cheque date, the drawer's knowledge is presumed | day 90 shown as "best evidence date", never as the end of the case | <https://lawphil.net/statutes/bataspam/bp1979/bp_22_1979.html> (22 Dec 2026) | corrected and confirmed by a second reader |
| BP 22 s.2: five banking days to pay after receiving notice of dishonor | 5 banking days, Saturdays, Sundays and **your** holiday list skipped | same (22 Dec 2026) | confirmed by a second reader |
| Stale cheque, banking practice | day 180 | stated in the corrected law check of 22 Dec 2026; this tool did not re-read the page that states it | **check with your bank** |
| Carlos v. People, G.R. No. 277047 (2026): personal service first, then registered mail or verified e-mail/chat, sworn statement of service; a bank's text or e-mail is not the notice | warnings only | <https://dmclawph.com/blogs/bounced-checks-just-got-harder-to-escape-supreme-court-issues-new-rules-on-the-notice-of-dishonor-in-b-p-22-cases-carlos-v-people-g-r-no-277047/> (22 Dec 2026; the court's own site blocked reading) | as reported by a law firm |

Every figure above comes from the catalog's law check of 22 December 2026, except the RBI circular on cheque validity, found by the reviewer's web search on 29 December 2026.

## Install and run

Needs Go 1.25 or later and nothing else.

```sh
go build
./pdc-cheque-register-deposit-scheduler -addr 127.0.0.1:8080 -data ./pdc-cheque-register-deposit-scheduler-data.json
# open http://127.0.0.1:8080
```

Tests: `gofmt -l . && go vet ./... && go test ./...`

## Your data

One JSON file at the `-data` path, written atomically (temporary file, flush, rename) with permissions `0600`: readable by your own user account on that computer and by anyone who can sign in as you, has administrator rights, or gets a copy of the file or its backups. It holds other people's names, banks and cheque numbers. It is never sent anywhere; the CSV export is named `pdc-register.csv` and carries no name or number in its file name. An empty, cut-off, renumbered or otherwise damaged file is refused at start-up with a message, never opened as an empty register.

## Scope and accuracy

- It **prepares; it never sends**. No SMS, e-mail, WhatsApp or post leaves this tool. "Notice sent" is something you record after you have sent it.
- It cannot see your bank. The overdraw check knows only the balances and cheques you type in, and says so on every account.
- It ships **no bank-holiday list**. Philippine banking days skip only the holidays you enter.
- It computes **no BP 22 filing deadline** (no prescription period) and does not track any court case. For India, the case continues in the Section 138 case tracker.
- The India notice window is counted from the return memo date, the earliest reading; if you learnt of the return later, the real window may run later. The complaint date is the earlier of the two defensible readings.
- A complaint date falling on a Sunday is flagged, never used to extend it. Court holidays are not known to the tool.
- It is a calculator and a register, not legal advice. Check every date with your advocate or lawyer.

## Licence

MIT. See `LICENSE`.
