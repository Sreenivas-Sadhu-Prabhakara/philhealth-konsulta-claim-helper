# PhilHealth YAKAP (formerly Konsulta) Claim Helper

A free, single-binary tool for a **PhilHealth YAKAP clinic** — the primary care benefit that was the Konsulta package until 2025: register members, record their profiling data, empanelment and the services you rendered at each encounter, check them for completeness, and export exactly what you entered.

It runs on your own machine, serves a small web interface from the binary itself, and keeps everything in one local JSON file. It makes **no outbound network call of any kind** and is connected to no PhilHealth system.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free, open-source tools for micro and small businesses in India and the Philippines.

## Read this before you use it

**The rules changed on 1 January 2027.** Konsulta became the **Yaman ng Kalusugan Program (YAKAP)** in 2025. PhilHealth Circular No. 2026-0025 governs encounters from 1 January 2027 and repeals Circular No. 2024-0013:

- **The upload is the claim.** The complete upload of each encounter's mandatory health data through a **PhilHealth-certified EMR** counts as filing the claim, due in real time or within **5 calendar days**. A later upload goes to the next payment cycle.
- **eKonsulta takes no new data after 31 December 2026.** The one exception is a clinic's pending 2026 data. Certified EMR providers are listed at <https://www.philhealth.gov.ph/partners/csp/>.
- **This tool submits nothing, and its export is not accepted by PhilHealth.** It is a completeness check and a record for your clinic.
- **Payment is a yearly capitation per empanelled member**, not a fee per visit.

**The requirement set this tool checks against is this tool's own working interpretation of the YAKAP package. It is not a copy of any PhilHealth issuance.**

PhilHealth sets what a YAKAP clinic has to record, and it changes it. This tool could not source most of it, so it does the only honest thing available: it keeps **every** requirement in one editable file — [`internal/konsulta/rules.json`](internal/konsulta/rules.json) — and makes each requirement declare its own standing wherever it appears:

- **sourced** — a named instrument is quoted against it, and the quote is shown with the verdict.
- **unverified** — this tool could not source it. You are looking at an assumption, and the interface says so on the field, in the finding, in the exported package and in the rule set listing.

Of the 28 requirements shipped, **5 are sourced and 23 are unverified**. The sourced ones are the Data Privacy Act consent and the four YAKAP checks in the table below. Verify the set against PhilHealth Circulars 2025-0017 and 2026-0025, and against what your own PhilHealth office asks of your facility, then edit the file — or point the tool at your own with `-rules`.

**A requirement with a `from` date judges only encounters on or after that date**, so a claim made under the earlier rule keeps the earlier rule. A claim whose encounters are all before 16 November 2025 is checked exactly as before.

There is **no capitation rate and no benefit schedule anywhere in this tool**. Any amount in it is a figure you typed in.

## What it does

**Registers members and their profiling data.** The registration form is drawn from the requirement set, so it is the same list the completeness check uses — one place to edit, and no form field that no rule knows about.

**Records what was rendered.** A visit, a screening, a laboratory test, a medicine, a referral, with the date, your own code if you were given one, a quantity and — optionally — the amount you are claiming for it. Each line also carries the checks made on every encounter: the **PhilHealth Check Utility (PCU)** identity and liveness check and, for encounters from 1 January 2027, the **date you uploaded it through your certified EMR**. The upload date can be added later as a correction of the entry. The tool shows the 5-day due date, and marks an upload after it as late (a warning, not a block).

**Checks a claim package for completeness, and explains itself.** The verdict is never a bare red cross. Every requirement produces a finding that names the requirement, says exactly what about the record failed it, and carries where the requirement came from:

```
OUTSTANDING — THESE BLOCK THE CLAIM (1)

  Date this encounter's health data was uploaded through your PhilHealth-certified EMR
                                                            [blocking] [sourced]
  Consultation on 2027-01-04: no date recorded yet; due by 2027-01-09
  Where this comes from: PhilHealth Circular No. 2026-0025, Sections V.B.6.d, V.B.6.j
  and V.B.6.k

12 of the 28 requirements checked here could block a claim and are ones this tool
could not source. Verify this set against PhilHealth Circulars 2025-0017 and 2026-0025.
```

A complete verdict carries the same warning, because "complete" here means "complete against this requirement set" and nothing more.

**Exports the package, exactly as entered.** One JSON file holding the member record, the claimed services, the completeness report and the trail of entries behind them. Nothing is trimmed, re-cased, re-spaced or reformatted on the way out: `de la  Cruz` stays `de la  Cruz`, and a PIN typed `01-234567890-1` exports with its separators. The export round-trips byte for byte, and there is a test that says so.

The export is **this tool's own format** and says so in the file itself. It is not a PhilHealth submission file, no part of it is a PhilHealth-specified layout, and from 1 January 2027 PhilHealth takes encounter data only through a certified EMR.

## Who it's for

Small primary-care clinics accredited as **PhilHealth YAKAP clinics** (formerly Konsulta package providers), and the clinic staff who do the registering, the profiling and the paperwork — usually the same person who sees the patients.

## The named rules it implements

Every figure and date below sits in one place: its requirement in [`internal/konsulta/rules.json`](internal/konsulta/rules.json), with its source and `from` date beside it. The sources were read on 28 December 2026.

| Rule the tool implements | Applies to encounters | Instrument and source |
| --- | --- | --- |
| A PCU identity and liveness check at every encounter (or a Patient Verification Code when the PCU cannot validate); a missing check returns the transaction, with 60 calendar days to correct it | from 16 Nov 2025 (30 days after publication on 17 Oct 2025, as the tool counts it) | PhilHealth Circular No. 2025-0017, Sec. V.E.1 — <https://www.philhealth.gov.ph/circulars/2025/PC2025-0017.pdf>; Advisory No. 2025-0077 (23 Dec 2025) — <https://www.philhealth.gov.ph/advisories/2025/PA2025-0077.pdf>; Circular No. 2026-0025, Secs. V.B.3.l and V.B.5.p — <https://www.philhealth.gov.ph/circulars/2026/PC2026-0025.pdf> |
| First patient encounter date, and a YAKAP Empanelment Slip (YES) / Mutual Care Agreement (MCA) signed after it | from 1 Jan 2026 | Circular No. 2025-0017, Secs. V.E.1.b and VI.B; Advisory No. 2025-0077 |
| The YES/MCA is valid for one calendar year and is renewed every year; renewal for the next year may begin on 1 October. A slip signed from 1 October counts for the next year with a note: a first empanelment signed then lasts only to 31 December | from 1 Jan 2026 | Circular No. 2026-0025, Secs. V.A.2.e, V.B.2.g and V.B.2.j (item k.2 as printed) |
| Each encounter's health data is uploaded through a PhilHealth-certified EMR in real time or within 5 calendar days; that upload is the claim; a later one goes to the next payment cycle | from 1 Jan 2027 | Circular No. 2026-0025, Secs. V.B.6.d, V.B.6.j and V.B.6.k, effective 1 Jan 2027 (Sec. X) |
| eKonsulta is usable until 31 Dec 2026, except for pending 2026 data (shown as text only; this tool talks to neither system) | to 31 Dec 2026 | Circular No. 2026-0025, Sec. VII.F and its schedule annex; Advisory No. 2025-0077 |
| Encounters to 31 Dec 2026 fall under Circular No. 2024-0013 with Circular No. 2025-0017; Circular No. 2026-0025 repeals 2024-0013 and amends 2025-0017 (shown as text only) | — | Circular No. 2026-0025, Sec. IX |
| A member's health information is sensitive personal information and its processing is restricted; the tool records that the facility obtained and filed the member's consent | always | **Data Privacy Act of 2012 (Republic Act No. 10173)** |
| Everything else in the requirement set | — | **Not sourced.** This tool's working interpretation — see the rule set listing in the app, where each one says so |

The **Universal Health Care Act (Republic Act No. 11223)** is the statute YAKAP sits under (Circular 2026-0025 cites its Section 6(b)). No rule in this tool is derived from it.

**If you run your own `-rules` file** copied from an earlier release, it does not get these requirements by itself. The app then shows a banner naming each missing requirement, the date it applies from and its source, and offers **Add these to my requirement set**. That button appends them to your file (nothing already in it changes) and keeps a copy of the file as it was beside it. Until you press it, your claims are checked without them, and the startup log says so too.

**What is deliberately absent, and why:**

| Not in this tool | Why |
| --- | --- |
| The YAKAP capitation amounts | PhilHealth pays a yearly capitation per empanelled member, in tranches, not per visit. This tool does not compute it. You enter your own figures. |
| A benefit schedule — which tests, which medicines, which screenings | PhilHealth's to publish. Listing a guess would read as a benefit schedule. |
| A submission file layout or route | From 1 January 2027 data goes only through a PhilHealth-certified EMR. The export is this tool's own format and says so. |
| Any connection to PhilHealth or any portal | There is none, and there is not going to be one. |

## Install and run

One binary, nothing outside the Go standard library. With Go 1.25 or later:

```sh
# build it once, then run the binary anywhere
go build -o philhealth-konsulta-claim-helper .
./philhealth-konsulta-claim-helper

# or run it straight from the source directory
go run .

# a different port, a different data file, your own requirement set
./philhealth-konsulta-claim-helper -addr 127.0.0.1:8137 \
  -data ~/yakap/register.json -rules ~/yakap/our-rules.json
```

Then open <http://127.0.0.1:8080/>. It binds to the loopback address, so it is not reachable from your network unless you deliberately change `-addr`.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8080` | Address to listen on. Loopback only. |
| `-data` | `./philhealth-konsulta-claim-helper-data.json` | Path to the local data file. |
| `-rules` | *(empty)* | Your own requirement set. Empty means the built-in one. A file that is given and cannot be loaded stops the tool starting, rather than falling back silently. |

Run the tests with `go test ./...`.

## The register is a book, not a spreadsheet

A claim is money and a submission, so the register is kept the way a book of account is kept.

- **Append-only.** Nothing is edited in place and nothing is deleted.
- **No back-dating.** The tool stamps every entry with its own clock at the moment of the append. No caller supplies that stamp. A service cannot be dated in the future, a claim period cannot end in the future, and a member cannot be registered on a day that has not happened.
- **Corrections are new entries.** A correction names the entry it replaces and says why; the original stays in the file, visible, marked as superseded. An entry made in error is withdrawn the same way — the record goes out of the live list and every entry behind it stays in the trail.
- **Only the current version of a record can be corrected**, so two people correcting the same record cannot quietly produce two divergent versions of it.
- **Money is a whole number of centavos**, end to end — in the type system, in the data file and in the export. Never a binary float. ₱1,234.56 is `123456`, and twenty of them add up to the figure you typed.

## Where your data is stored, and who can read it

In the single JSON file named by `-data`. It holds your members' **PhilHealth Identification Numbers and their profiling answers**, which is information about named people's health.

Under the **Data Privacy Act of 2012 (Republic Act No. 10173)**, information about an individual's health is sensitive personal information and its processing is restricted. This tool keeps all of it in that one file and sends it nowhere.

**Exactly who can read that file:**

1. the operating-system account that runs this tool;
2. anyone who can read that account's files — an administrator or `root` on that machine;
3. anyone holding a copy of it: a backup, a cloud-synced folder, a shared drive, a pen drive.

That is the whole list, and this tool cannot lengthen or shorten it. What it does do: it writes the file with owner-only permissions (`0600`), creates any directory it has to create owner-only (`0700`), and writes atomically — to a temporary file in the same directory, then renamed into place — so an interrupted write cannot corrupt what you already had. Back it up by copying that one file, and treat the copy exactly as you would treat a paper chart.

**The PIN is treated as what it is.** It is never written to a log — this tool keeps no request log at all — never put into a file name, and never repeated back in an error message or a validation finding. A finding about a PIN of the wrong length says *"what is recorded holds 7 digits; this requirement set expects 12"* and does not quote the number. The export is named `konsulta-claim-C0001-2026-03-04.json`: the claim's register reference and the date, and no part of the member's identity, because file names end up in download folders, email subject lines and backup listings read by people who were never meant to have the record.

The exported package *does* contain the PIN, because it is the clinic's own record of its own claim.

Nothing else leaves your machine. The interface is embedded in the binary, the tool binds to loopback, and it makes **no outbound network call of any kind** — no account, no telemetry, no analytics, no update check, no third-party script or font.

## Scope and accuracy

This is a records and completeness tool. **It is not legal advice, it is not medical advice, it is not a filing service, it submits nothing on your behalf, and it is connected to no PhilHealth system.**

- **"Complete" means complete against this requirement set.** It is not approval, not eligibility, and not a prediction of what PhilHealth will accept. Twelve of the requirements that can block a claim are ones this tool could not source.
- **It cannot see your EMR or the PCU.** The PCU check and the upload date are what you record here; the tool cannot confirm that either happened.
- **Each service line is its own encounter.** A consultation and the medicine given at it both need the PCU answer.
- **The empanelment check holds one YES/MCA date per member.** It is checked against the year of the latest encounter in what is being checked. A claim that spans two calendar years is judged against the later year's slip only, so assemble one claim per calendar year.
- **It knows only what you typed in.** A service you did not record cannot appear in a claim, and a date typed wrongly stays wrong.
- **It asserts nothing about eligibility.** Whether a member is assigned to and empanelled with your facility for YAKAP purposes, whether their membership is active, and what the package covers for them are PhilHealth's to say.
- **It does not hold documents.** No consent form, no laboratory result, no chart. It records that your facility obtained the consent; the document stays wherever your facility keeps it.
- **It does not interpret the Data Privacy Act for you.** It names the Act, keeps the data local and owner-only, and tells you who can read the file. Your facility's own privacy notice and obligations are yours.

Before you rely on it: verify the requirement set against PhilHealth Circulars 2025-0017 and 2026-0025, any later YAKAP issuance, and what your own PhilHealth office asks of your facility.

MIT licensed.
