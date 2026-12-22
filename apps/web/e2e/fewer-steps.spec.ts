import { expect, test, type Page } from '@playwright/test'

async function signUp(page: Page): Promise<string> {
  await page.goto('/auth/sign-up')
  await page.getByLabel(/Nama Anda/).fill('Uji Coba')
  await page.getByLabel(/^Email$/).fill(`steps-${Date.now()}@example.test`)
  await page.getByLabel(/Kata sandi/).fill('rahasia-sekali-123')
  await page.getByLabel(/Nama usaha/).fill('Toko Uji')
  await page.getByRole('button', { name: /Buat akun/ }).click()
  await expect(page).toHaveURL(/\/b\/[0-9a-f-]{36}/, { timeout: 20_000 })
  return `/b/${/\/b\/([0-9a-f-]{36})/.exec(page.url())![1]!}`
}

// One business, start to finish: leaving a form asks first, a contact's page
// starts its documents, and saving can go straight on to the next one.
test('contact to invoice to copy, without losing work', async ({ page }) => {
  const base = await signUp(page)
  const dialog = page.getByRole('dialog')

  // A half-filled drawer asks before it closes, and keeps the input.
  await page.goto(`${base}/contacts`)
  await page.getByRole('button', { name: 'Tambah kontak' }).first().click()
  const name = dialog.getByLabel('Nama', { exact: true }).first()
  await name.fill('CV Langganan')
  await page.keyboard.press('Escape')
  await expect(page.getByText('Tinggalkan tanpa menyimpan?')).toBeVisible()
  await page.getByRole('button', { name: 'Lanjut mengisi' }).click()
  await expect(name).toHaveValue('CV Langganan')
  await dialog.getByRole('button', { name: 'Simpan' }).click()
  await expect(page).toHaveURL(/contacts\/[0-9a-f-]{36}$/)

  // An invoice from the contact's page has the customer filled in.
  await page.getByRole('button', { name: 'Buat', exact: true }).click()
  await page.getByRole('menuitem', { name: 'Faktur baru' }).click()
  const customer = page.getByLabel('Pelanggan', { exact: true })
  await expect(customer).toHaveValue('CV Langganan')

  // Untouched, it can be left freely; with input it asks.
  await page.getByRole('link', { name: 'Faktur', exact: true }).last().click()
  await expect(page).toHaveURL(/sales\/invoices$/)
  await page.goBack()
  await expect(customer).toHaveValue('CV Langganan')
  await page.getByPlaceholder('Keterangan').first().fill('Jasa pasang')
  await page.getByLabel('Harga satuan').first().fill('250000')
  await page.goBack()
  await expect(page.getByText('Tinggalkan tanpa menyimpan?')).toBeVisible()
  await page.getByRole('button', { name: 'Lanjut mengisi' }).click()
  await expect(page.getByPlaceholder('Keterangan').first()).toHaveValue('Jasa pasang')

  // Issuing it leaves without a question.
  await page.getByRole('button', { name: 'Terbitkan', exact: true }).click()
  await expect(page).toHaveURL(/invoices\/[0-9a-f-]{36}$/)
  const first = page.url()

  // A copy has the same customer and line, and becomes its own invoice.
  await page.getByRole('link', { name: 'Duplikat' }).click()
  await expect(customer).toHaveValue('CV Langganan')
  await expect(page.getByPlaceholder('Keterangan').first()).toHaveValue('Jasa pasang')
  await page.getByRole('button', { name: 'Terbitkan', exact: true }).click()
  await expect(page).toHaveURL(/invoices\/[0-9a-f-]{36}$/)
  expect(page.url()).not.toBe(first)

  // Issue and add another: a blank form with the same date.
  await page.goto(`${base}/sales/invoices/new`)
  await customer.click()
  await customer.fill('CV Langganan')
  await expect(page.getByRole('option', { name: /CV Langganan/ }).first()).toBeVisible()
  await page.keyboard.press('Enter')
  await expect(customer).toHaveValue('CV Langganan')
  await page.getByPlaceholder('Keterangan').first().fill('Jasa rawat')
  await page.getByLabel('Harga satuan').first().fill('100000')
  await page.getByRole('button', { name: 'Terbitkan dan buat lagi' }).click()
  await expect(page.getByPlaceholder('Keterangan').first()).toHaveValue('')
  await expect(customer).toHaveValue('')
  await expect(page).toHaveURL(/invoices\/new$/)
  await page.goto(`${base}/sales/invoices`)
  await expect(page.getByText('CV Langganan')).toHaveCount(3)
})
