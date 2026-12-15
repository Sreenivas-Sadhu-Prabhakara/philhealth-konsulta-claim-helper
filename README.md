# PhilHealth Konsulta Claim Helper

A free, single-binary tool for a **PhilHealth Konsulta provider clinic**: register members, record their profiling data and the services you rendered, check a claim package for completeness, and export exactly what you entered.

It runs on your own machine, serves a small web interface from the binary itself, and keeps everything in one local JSON file. It makes **no outbound network call of any kind** and is connected to no PhilHealth system.

Part of [Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/) — free, open-source tools for micro and small businesses in India and the Philippines.

## Read this before you use it

**The requirement set this tool checks against is this tool's own working interpretation of the Konsulta package. It is not a copy of any PhilHealth issuance.**

PhilHealth sets what a Konsulta claim has to contain, and it changes it. This tool could not source most of it, so it does the only honest thing available: it keeps **every** requirement in one editable file — [`internal/konsulta/rules.json`](internal/konsulta/rules.json) — and makes each requirement declare its own standing wherever it appears:

- **sourced** — a named instrument is quoted against it, and the quote is shown with the verdict.
- **unverified** — this tool could not source it. You are looking at an assumption, and the interface says so on the field, in the finding, in the exported package and in the rule set listing.

Of the 24 requirements shipped, **1 is sourced and 23 are unverified**. Verify the set against the current PhilHealth Konsulta circular, and against what your own PhilHealth regional office asks of your facility, then edit the file — or point the tool at your own with `-rules`.

There is **no circular number, no package rate and no benefit schedule anywhere in this repository**, because none could be confirmed. Any amount in this tool is a figure you typed in.

## What it does

**Registers members and their profiling data.** The registration form is drawn from the requirement set, so it is the same list the completeness check uses — one place to edit, and no form field that no rule knows about.

**Records what was rendered.** A visit, a screening, a laboratory test, a medicine, a referral, with the date, your own code if you were given one, a quantity and — optionally — the amount you are claiming for it.

**Checks a claim package for completeness, and explains itself.** The verdict is never a bare red cross. Every requirement produces a finding that names the requirement, says exactly what about the record failed it, and carries where the requirement came from:

```
OUTSTANDING — THESE BLOCK THE CLAIM (1)

  At least one consultation or visit in the claim period   [blocking] [unverified]
  none of the 1 services in this claim is a Consultation / visit
  Unverified: this tool could not source this requirement. It is this tool's working
  interpretation of the Konsulta package — check it against the current PhilHealth
  Konsulta circular, and edit the requirement set if it is wrong.

12 of the 24 requirements checked here could block a claim and are ones this tool
could not source. Verify this set against the current PhilHealth Konsulta circular
before submitting anything.
```

A complete verdict carries the same warning, because "complete" here means "complete against this requirement set" and nothing more.

**Exports the package, exactly as entered.** One JSON file holding the member record, the claimed services, the completeness report and the trail of entries behind them. Nothing is trimmed, re-cased, re-spaced or reformatted on the way out: `de la  Cruz` stays `de la  Cruz`, and a PIN typed `01-234567890-1` exports with its separators. The export round-trips byte for byte, and there is a test that says so.

The export is **this tool's own format** and says so in the file itself. It is not a PhilHealth submission file, and no part of it is a PhilHealth-specified layout.

## Who it's for

Small primary-care clinics accredited as **PhilHealth Konsulta package providers**, and the clinic staff who do the registering, the profiling and the paperwork — usually the same person who sees the patients.

## The named rules it implements

| Rule the tool implements | Instrument |
| --- | --- |
| A member's health information is sensitive personal information and its processing is restricted; the tool records that the facility obtained and filed the member's consent | **Data Privacy Act of 2012 (Republic Act No. 10173)** |
| Everything else in the requirement set | **Not sourced.** This tool's working interpretation — see the rule set listing in the app, where each one says so |

The **Universal Health Care Act (Republic Act No. 11223)** is the statute Konsulta sits under, and is named in the interface for that reason. No section of it is quoted and no rule in this tool is derived from it.

**What is deliberately absent, and why:**

| Not in this tool | Why |
| --- | --- |
| Any PhilHealth circular number | None could be confirmed. A wrong circular number is worse than none. |
| The Konsulta package rate, per member or otherwise | Could not be confirmed, and it has been revised. You enter your own figures. |
| A benefit schedule — which tests, which medicines, which screenings | PhilHealth's to publish. Listing a guess would read as a benefit schedule. |
| A submission file layout | PhilHealth's to specify. The export is this tool's own format and says so. |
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
  -data ~/konsulta/register.json -rules ~/konsulta/our-rules.json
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
- **It knows only what you typed in.** A service you did not record cannot appear in a claim, and a date typed wrongly stays wrong.
- **It asserts nothing about eligibility.** Whether a member is registered with your facility for Konsulta purposes, whether their membership is active, and what the package covers for them are PhilHealth's to say.
- **It does not hold documents.** No consent form, no laboratory result, no chart. It records that your facility obtained the consent; the document stays wherever your facility keeps it.
- **It does not interpret the Data Privacy Act for you.** It names the Act, keeps the data local and owner-only, and tells you who can read the file. Your facility's own privacy notice and obligations are yours.

Before you submit anything: verify the requirement set against the current PhilHealth Konsulta circular and against what your own PhilHealth regional office asks of your facility.

MIT licensed.
