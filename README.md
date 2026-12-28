# Export FX Margin & Realisation Planner

Part of **Open MSME**, free and open-source tools for micro and small businesses in India and the Philippines.
Hub: https://sreenivas-sadhu-prabhakara.github.io/openmsme/

## What it does

- **Margin across rates.** Enter a price in the invoice currency, your costs in your own currency (INR or PHP) and any costs you pay in the invoice currency. You get revenue, cost, margin and margin % at every spot rate in a range you choose.
- **Breakeven rate**, with and without forward cover. It is rounded to four decimals in the direction that keeps the margin at or above zero at the printed rate.
- **Forward cover.** Enter the amount sold forward and the bank's all-in forward rate. Each row shows the margin with the cover, and what the cover did compared with selling at that spot rate on the day.
- **Realisation deadline per shipment.** India uses FEMA 23(R)/2026-RB from a dated table keyed on export date and rupee settlement. The Philippines uses your own collection date, because the BSP source checked sets no period. Bank extensions are recorded separately. Money received is replayed by date, and status is shown as of any day.

## Who it's for

Small exporters of goods and services who quote in a foreign currency on a thin margin.

## The named rules it implements

Every rule figure lives in one file: `internal/fx/rules.go`.

| Rule | What the tool does with it | Source | Checked |
|---|---|---|---|
| FEMA 23(R)/2026-RB, as amended by FEMA 23(R)/(1)/2026-RB (22 Sep 2026), in force 1 Oct 2026 | 9 months from shipment (goods) or invoice (services); 12 months if invoiced and/or settled in INR; warehouse abroad from date of sale; project exports per contract; bank may extend | https://www.rbi.org.in/Scripts/NotificationUser.aspx?Id=13277 | 29 Dec 2026 (and the catalog's law_check, 22 Dec 2026) |
| FEMA 23(R)/(2)/2026-RB, Second Amendment (2 Nov 2026) | Services EDF treated as filed on giving the bank receipt information, for a resident individual or a remittance ≤ ₹10 lakh; else 30 days from end of invoice month; one EDF per month; non-software services on or before payment; bank may extend | same | 29 Dec 2026 |
| FEMA 23(R)/2026-RB: unrealised > 1 year past due | Shipment marked "caution": further exports only against full advance or irrevocable LC | same | 29 Dec 2026 |
| Exports dated 14 Nov 2025 to 4 Jun 2026: 15 months | Used, marked **secondary source** on every such shipment | https://www.corplawupdates.in/updates/fema-export-realisation-period-9-months-first-amendment-2026 | law_check 22 Dec 2026 |
| Exports dated 1 Jan 2025 to 13 Nov 2025, and 5 Jun to 30 Sep 2026: 9 months | Used, marked **secondary source** | https://www.xflowpay.com/blog/realisation-and-repatriation-of-export-proceeds | law_check 22 Dec 2026 |
| BSP Manual of Regulations on Foreign Exchange Transactions, ss. 17 and 20 (2016 consolidation) | No PH realisation period is computed; Export Declaration note on each PH shipment, marked "check current rules" | https://www.importlicensing.wto.org/sites/default/files/members/117/Bangko%20Sentral%20ng%20Pilipinas%20%28BSP%29%20Manual%20of%20Regulation%20on%20FE%20transactions_13.09.2016.pdf | 29 Dec 2026; the current manual on bsp.gov.ph could not be downloaded |

Tool conventions, which are not rules: "due soon" means within 30 days. A period is counted to the same day-number months later, clamped to the end of a shorter month. Amounts are rounded half away from zero to the minor unit.

## Install and run

```sh
go build
./export-fx-margin-realization-planner -addr 127.0.0.1:8080 -data ./export-fx-margin-realization-planner-data.json
```

Open http://127.0.0.1:8080. Tests: `gofmt -l . && go vet ./... && go test ./...`. The explainer page is `docs/index.html`.

## Scope and accuracy

- Money is held in integer minor units, and rates are exact fractions (`math/big.Rat`, at most four decimals). No binary float touches an amount. A comma is read only as a well-formed thousands separator, Indian (1,00,000) or international (100,000). `1,5` and `1,00,00` are refused.
- Rates are home currency per **one** unit of the invoice currency. A per-100 quote must be divided first.
- Not modelled: live rates, forward premiums worked from spot, bank charges, forward cancellation or rollover costs, cover larger than the invoice (refused), costs in a third currency, and three-decimal currencies.
- Pre-2025 Indian exports, project exports, and warehouse goods shipped before 1 Oct 2026 get no computed date. The tool says "not in this tool's data" and takes the date you enter.
- The shipment list is your own planning list. It can be edited and deleted, and it is not a statutory register. The bank's EDPMS entry is the record.
- It does not track export credit (packing credit) due dates. Take those from your bank's sanction letter.
- It does not make anyone compliant. Confirm due dates with your bank.

### Your data

Everything is in one JSON file, written with permission 0600 (readable by your own user account and by administrators of the machine). It holds buyer names, invoice values and receipts. Nothing is sent anywhere: the program makes no outbound network connection. Buyer names and references never appear in the program's log output.

## Licence

MIT. See `LICENSE`.
