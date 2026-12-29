// Makes the GSTR-3B test PDFs in internal/portal/gstr3b/testdata from invented figures, laid out
// like the notified FORM GSTR-3B (CGST Rules, rule 61(5)) with the 2022 wording of Table 4 and
// Table 3.1.1. No real return was used. Run from web/: node scripts/make-gstr3b-pdfs.mjs
//
// [ASSUMPTION] The PDF the GST portal gives for a filed GSTR-3B follows the notified form; this
// needs checking on the first real one.
import { mkdirSync } from 'node:fs'
import path from 'node:path'
import { chromium } from '@playwright/test'

const out = path.resolve(import.meta.dirname, '..', '..', 'internal', 'portal', 'gstr3b', 'testdata')

const esc = (s) => String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;')
const grey = 'g' // a cell that does not apply

function table(title, head, rows, thead) {
  const th = thead ?? `<tr>${head.map((h) => `<th>${esc(h)}</th>`).join('')}</tr>`
  const tr = rows
    .map((r) => {
      const [label, ...cells] = r
      const strong = label.startsWith('!') ? ' class="b"' : ''
      const tds = cells.map((c) => (c === grey ? '<td class="grey"></td>' : `<td class="n">${esc(c)}</td>`)).join('')
      return `<tr><td${strong}>${esc(label.replace(/^!/, ''))}</td>${tds}</tr>`
    })
    .join('')
  return `<h2>${esc(title)}</h2><table${thead ? ' class="t61"' : ''}><thead>${th}</thead><tbody>${tr}</tbody></table>`
}

const t61head =
  '<tr><th rowspan="2">Description</th><th rowspan="2">Tax payable</th><th colspan="4">Paid through ITC</th>' +
  '<th rowspan="2">Tax paid TDS/TCS</th><th rowspan="2">Tax/Cess paid in cash</th><th rowspan="2">Interest</th><th rowspan="2">Late Fee</th></tr>' +
  '<tr><th>Integrated Tax</th><th>Central Tax</th><th>State/UT Tax</th><th>Cess</th></tr>'

function page(r) {
  const t4 = ['Details', 'Integrated Tax', 'Central Tax', 'State/UT Tax', 'Cess']
  const t31 = ['Nature of Supplies', 'Total Taxable value', 'Integrated Tax', 'Central Tax', 'State/UT Tax', 'Cess']
  return `<!DOCTYPE html><html><head><meta charset="utf-8"><style>
  body { font-family: Arial, sans-serif; font-size: 9pt; margin: 0; }
  h1 { font-size: 12pt; text-align: center; margin: 0 0 6px; }
  h2 { font-size: 9.5pt; margin: 12px 0 4px; }
  table { border-collapse: collapse; width: 100%; table-layout: fixed; }
  th, td { border: 1px solid #555; padding: 2px 4px; vertical-align: middle; }
  th { background: #ddd; font-weight: bold; }
  td.n { text-align: right; }
  td.grey { background: #999; }
  td.b { font-weight: bold; }
  td:first-child, th:first-child { width: 38%; }
  table.t61 td:first-child, table.t61 th:first-child { width: 16%; }
  table.t61 { font-size: 8pt; }
  .hdr td:first-child { width: 40%; }
  </style></head><body>
  <h1>Form GSTR-3B</h1>
  <p style="text-align:center;margin:0 0 6px">[See rule 61(5)]</p>
  <table class="hdr"><tbody>
    <tr><td>Year</td><td>${esc(r.year)}</td></tr>
    <tr><td>Period</td><td>${esc(r.month)}</td></tr>
    <tr><td>1. GSTIN</td><td>${esc(r.gstin)}</td></tr>
    <tr><td>2(a). Legal name of the registered person</td><td>${esc(r.name)}</td></tr>
    <tr><td>2(b). Trade name, if any</td><td>${esc(r.name)}</td></tr>
    <tr><td>2(c). ARN</td><td>${esc(r.arn)}</td></tr>
    <tr><td>2(d). Date of ARN</td><td>${esc(r.arnDate)}</td></tr>
  </tbody></table>
  ${table('3.1 Details of Outward supplies and inward supplies liable to reverse charge', t31, r.t31)}
  ${r.t311 ? table('3.1.1 Details of Supplies notified under section 9(5) of the CGST Act, 2017', t31, r.t311) : ''}
  ${table('3.2 Of the supplies shown in 3.1 (a) above, details of inter-State supplies made to unregistered persons, composition taxable persons and UIN holders', ['Nature of Supplies', 'Place of Supply (State/UT)', 'Total Taxable value', 'Amount of Integrated Tax'], r.t32)}
  ${table('4. Eligible ITC', t4, r.t4)}
  ${table('5. Values of exempt, nil-rated and non-GST inward supplies', ['Nature of supplies', 'Inter-State supplies', 'Intra-State supplies'], r.t5)}
  ${table('5.1 Interest & late fee payable', ['Description', 'Integrated Tax', 'Central Tax', 'State/UT Tax', 'Cess'], r.t51)}
  ${table('6.1 Payment of tax', [], r.t61, t61head)}
  <p>Verification: I hereby solemnly affirm and declare that the information given herein above is true and correct to the best of my knowledge and belief and nothing has been concealed therefrom.</p>
  </body></html>`
}

const z = '0.00'
// Shree Test Traders Pvt Ltd, April 2026: invented figures.
const april = {
  year: '2026-27',
  month: 'April',
  gstin: '27AAACS1234Q1Z5',
  name: 'SHREE TEST TRADERS PVT LTD',
  arn: 'AA2704260000001',
  arnDate: '20-05-2026',
  t31: [
    ['(a) Outward taxable supplies (other than zero rated, nil rated and exempted)', '3,10,000.00', '9,000.00', '23,400.00', '23,400.00', z],
    ['(b) Outward taxable supplies (zero rated)', '40,000.00', z, grey, grey, z],
    ['(c) Other outward supplies (nil rated, exempted)', '5,000.00', grey, grey, grey, grey],
    ['(d) Inward supplies (liable to reverse charge)', '10,000.00', z, '900.00', '900.00', z],
    ['(e) Non-GST outward supplies', '2,000.00', grey, grey, grey, grey],
  ],
  t311: [
    ['(i) Taxable supplies on which electronic commerce operator pays tax u/s 9(5) [to be furnished by the electronic commerce operator]', z, z, z, z, z],
    ['(ii) Taxable supplies made by the registered person through electronic commerce operator, on which electronic commerce operator is required to pay tax u/s 9(5) [to be furnished by the registered person making supplies through electronic commerce operator]', z, grey, grey, grey, grey],
  ],
  t32: [
    ['Supplies made to Unregistered Persons', '29-Karnataka', '30,000.00', '5,400.00'],
    ['', '24-Gujarat', '20,000.00', '3,600.00'],
    ['Supplies made to Composition Taxable Persons', '', '', ''],
    ['Supplies made to UIN holders', '', '', ''],
  ],
  t4: [
    ['!(A) ITC Available (whether in full or part)', '', '', '', ''],
    ['(1) Import of goods', '3,600.50', z, z, z],
    ['(2) Import of services', z, z, z, z],
    ['(3) Inward supplies liable to reverse charge (other than 1 & 2 above)', z, '900.00', '900.00', z],
    ['(4) Inward supplies from ISD', z, '150.00', '150.00', z],
    ['(5) All other ITC', '1,800.00', '2,700.00', '2,700.00', z],
    ['!(B) ITC Reversed', '', '', '', ''],
    ['(1) As per rules 38, 42 & 43 of CGST Rules and section 17(5)', z, z, z, z],
    ['(2) Others', z, z, z, z],
    ['!(C) Net ITC available (A) - (B)', '5,400.50', '3,750.00', '3,750.00', z],
    ['!(D) Other Details', '', '', '', ''],
    ['(1) ITC reclaimed which was reversed under Table 4(B)(2) in earlier tax period', z, z, z, z],
    ['(2) Ineligible ITC under section 16(4) & ITC restricted due to PoS rules', z, '90.00', '90.00', z],
  ],
  t5: [
    ['From a supplier under composition scheme, Exempt and Nil rated supply', z, '1,500.00'],
    ['Non GST supply', z, '3,000.00'],
  ],
  t51: [
    ['Interest', z, z, z, z],
    ['Late fee', grey, z, z, grey],
  ],
  t61: [
    ['!Other than reverse charge', '', '', '', '', '', '', '', '', ''],
    ['Integrated Tax', '9,000.00', '5,400.50', z, z, grey, grey, '3,599.50', z, z],
    ['Central Tax', '23,400.00', z, '3,750.00', grey, grey, grey, '19,650.00', z, z],
    ['State/UT Tax', '23,400.00', z, grey, '3,750.00', grey, grey, '19,650.00', z, z],
    ['Cess', z, grey, grey, grey, z, grey, z, z, z],
    ['!Reverse charge', '', '', '', '', '', '', '', '', ''],
    ['Integrated Tax', z, grey, grey, grey, grey, grey, z, grey, grey],
    ['Central Tax', '900.00', grey, grey, grey, grey, grey, '900.00', grey, grey],
    ['State/UT Tax', '900.00', grey, grey, grey, grey, grey, '900.00', grey, grey],
    ['Cess', z, grey, grey, grey, grey, grey, z, grey, grey],
  ],
}

// The same return in the 2017 layout: no Table 3.1.1, the old Table 4 wording, and one cell of
// Table 4 left empty, which the reader must leave blank and highlighted.
const old = {
  ...april,
  t311: null,
  t4: april.t4.map((r) => {
    if (r[0].startsWith('(1) As per rules')) return ['(1) As per Rule 42 & 43 of CGST Rules', ...r.slice(1)]
    if (r[0].startsWith('!(D)')) return ['!(D) Ineligible ITC', ...r.slice(1)]
    if (r[0].startsWith('(1) ITC reclaimed')) return ['(1) As per section 17(5)', ...r.slice(1)]
    if (r[0].startsWith('(2) Ineligible')) return ['(2) Others', ...r.slice(1)]
    if (r[0].startsWith('(4) Inward supplies from ISD')) return [r[0], z, '', '150.00', z]
    return r
  }),
}

// The test company's April 2026 as the app prepares it from the recorded books and the clean
// GSTR-2B (internal/recon/testdata/gstr2b-books-202604.json), every blank entered as 0: a filed
// return that agrees with the books, for the reconciliation's zero-findings test.
const t0 = [z, z, z, z]
const books = {
  ...april,
  t31: [
    ['(a) Outward taxable supplies (other than zero rated, nil rated and exempted)', '50,000.00', '1,800.00', '3,275.00', '3,275.00', z],
    ['(b) Outward taxable supplies (zero rated)', z, z, grey, grey, z],
    ['(c) Other outward supplies (nil rated, exempted)', z, grey, grey, grey, grey],
    ['(d) Inward supplies (liable to reverse charge)', z, z, z, z, z],
    ['(e) Non-GST outward supplies', z, grey, grey, grey, grey],
  ],
  t32: [
    ['Supplies made to Unregistered Persons', '', '', ''],
    ['Supplies made to Composition Taxable Persons', '', '', ''],
    ['Supplies made to UIN holders', '', '', ''],
  ],
  t4: april.t4.map((r) => {
    if (r[0].startsWith('!')) {
      if (r[0].startsWith('!(C)')) return [r[0], '5,400.00', '720.00', '720.00', z]
      return r
    }
    if (r[0].startsWith('(5) All other ITC')) return [r[0], '5,400.00', '720.00', '720.00', z]
    return [r[0], ...t0]
  }),
  t5: april.t5.map((r) => [r[0], z, z]),
  t61: [
    ['!Other than reverse charge', '', '', '', '', '', '', '', '', ''],
    ['Integrated Tax', '1,800.00', '1,800.00', z, z, grey, grey, z, z, z],
    ['Central Tax', '3,275.00', z, '720.00', grey, grey, grey, '2,555.00', z, z],
    ['State/UT Tax', '3,275.00', z, grey, '720.00', grey, grey, '2,555.00', z, z],
    ['Cess', z, grey, grey, grey, z, grey, z, z, z],
    ['!Reverse charge', '', '', '', '', '', '', '', '', ''],
    ['Integrated Tax', z, grey, grey, grey, grey, grey, z, grey, grey],
    ['Central Tax', z, grey, grey, grey, grey, grey, z, grey, grey],
    ['State/UT Tax', z, grey, grey, grey, grey, grey, z, grey, grey],
    ['Cess', z, grey, grey, grey, grey, grey, z, grey, grey],
  ],
}

mkdirSync(out, { recursive: true })
const browser = await chromium.launch()
const pg = await browser.newPage()
for (const [file, html] of [
  ['gstr3b-202604.pdf', page(april)],
  ['gstr3b-202604-old-layout.pdf', page(old)],
  ['gstr3b-202604-books.pdf', page(books)],
  ['not-gstr3b.pdf', '<!DOCTYPE html><html><body style="font-family:Arial"><h1>Tax Invoice</h1><p>Invoice No. INV-1, Total 1,180.00</p></body></html>'],
]) {
  await pg.setContent(html)
  await pg.pdf({ path: path.join(out, file), format: 'A4', margin: { top: '12mm', bottom: '12mm', left: '10mm', right: '10mm' } })
  console.log('wrote', file)
}
await browser.close()
