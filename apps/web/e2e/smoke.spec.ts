import { expect, test, type APIRequestContext } from '@playwright/test'

const API = process.env.API_URL ?? 'http://localhost:8080'

/** Calls the API with the browser's session cookie and a CSRF token. */
async function api(request: APIRequestContext) {
  const csrf = (await (await request.get(`${API}/api/v1/auth/csrf`)).json()) as { csrf_token: string }
  return async <T>(method: string, path: string, data?: unknown): Promise<T> => {
    const res = await request.fetch(`${API}/api/v1${path}`, {
      method,
      data,
      headers: { 'X-CSRF-Token': csrf.csrf_token, 'Content-Type': 'application/json' },
    })
    expect(res.status(), `${method} ${path}: ${await res.text()}`).toBeLessThan(400)
    return (await res.json()) as T
  }
}

test('sign up, invoice with PPN code 04, public page and paid claim', async ({ page, browser }) => {
  const email = `e2e-${Date.now()}@example.test`

  // 1. Sign up through the UI.
  await page.goto('/auth/sign-up')
  await page.getByLabel(/Nama Anda|Your name/).fill('Uji Coba')
  await page.getByLabel(/^Email$/).fill(email)
  await page.getByLabel(/Kata sandi|Password/).fill('rahasia-sekali-123')
  await page.getByLabel(/Nama usaha|Business name/).fill('Toko Uji E2E')
  await page.getByRole('button', { name: /Buat akun|Create account/ }).click()
  await expect(page).toHaveURL(/\/b\/[0-9a-f-]{36}/, { timeout: 20_000 })
  const businessId = /\/b\/([0-9a-f-]{36})/.exec(page.url())![1]

  // 2. Seed a customer and a posted invoice through the API (same session).
  const call = await api(page.request)
  const b = (p: string) => `/businesses/${businessId}${p}`
  const taxes = await call<{ id: string; code: string }[]>('GET', b('/taxes'))
  const ppn = taxes.find((x) => x.code === 'PPN12')!.id
  const customer = await call<{ id: string }>('POST', b('/contacts'), {
    name: 'PT Pelanggan Uji', is_customer: true, tax_id_number: '0012345678901000', sales_transaction_code: '04',
  })
  const invoice = await call<{ id: string; number: string }>('POST', b('/sales/invoices'), {
    contact_id: customer.id, date: new Date().toISOString().slice(0, 10),
    lines: [{ description: 'Jasa konsultasi', qty: '1', unit_price: '1000000', tax_ids: [ppn] }],
  })

  // 3. The invoice page shows the code-04 totals: PPN 110.000, total 1.110.000.
  await page.goto(`/b/${businessId}/sales/invoices/${invoice.id}`)
  await expect(page.getByText(invoice.number).first()).toBeVisible()
  await expect(page.getByText(/110\.000/).first()).toBeVisible()
  await expect(page.getByText(/1\.110\.000/).first()).toBeVisible()

  // 4. Share, then open the public page without a session and claim payment.
  const share = await call<{ token: string }>('POST', b(`/sales/invoices/${invoice.id}/share`))
  const guest = await browser.newContext({ locale: 'id-ID' })
  const pub = await guest.newPage()
  await pub.goto(`/i/${share.token}`)
  await expect(pub.getByText(/Belum dibayar|Lewat jatuh tempo/).first()).toBeVisible()
  await pub.getByRole('button', { name: 'Saya sudah bayar' }).click()
  await pub.getByLabel(/Nama pengirim/).fill('PT Pelanggan Uji')
  await pub.getByRole('button', { name: 'Kirim konfirmasi' }).click()
  await expect(pub.getByText('Menunggu bank').first()).toBeVisible()
  await guest.close()

  // 5. The business sees the claim on the invoice list banner.
  await page.goto(`/b/${businessId}/sales/invoices`)
  await expect(page.getByText(/bilang sudah membayar/)).toBeVisible()
})
