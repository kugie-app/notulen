import { expect, test, type Page } from '@playwright/test'

async function signUp(page: Page): Promise<string> {
  await page.goto('/auth/sign-up')
  await page.getByLabel(/Nama Anda/).fill('Uji Coba')
  await page.getByLabel(/^Email$/).fill(`lists-${Date.now()}@example.test`)
  await page.getByLabel(/Kata sandi/).fill('rahasia-sekali-123')
  await page.getByLabel(/Nama usaha/).fill('Toko Uji')
  await page.getByRole('button', { name: /Buat akun/ }).click()
  await expect(page).toHaveURL(/\/b\/[0-9a-f-]{36}/, { timeout: 20_000 })
  return `/b/${/\/b\/([0-9a-f-]{36})/.exec(page.url())![1]!}`
}

async function addContact(page: Page, base: string, name: string, supplier: boolean): Promise<string> {
  await page.goto(`${base}/contacts`)
  await page.getByRole('button', { name: 'Tambah kontak' }).first().click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('Nama', { exact: true }).first().fill(name)
  if (supplier) await dialog.getByText('Supplier', { exact: true }).first().click()
  await dialog.getByRole('button', { name: 'Simpan' }).click()
  await expect(page).toHaveURL(/contacts\/[0-9a-f-]{36}$/)
  return page.url().split('/').pop()!
}

// Drafts typed from the keyboard, then issued and paid together from the list.
// One business, because sign-ups are rate limited.
test('type, issue and pay together; a bill keeps the order discount', async ({ page }) => {
  const base = await signUp(page)
  const contact = await addContact(page, base, 'CV Langganan', false)
  const what = page.getByPlaceholder('Keterangan')
  const price = page.getByLabel('Harga satuan')

  for (const amount of ['250000', '400000']) {
    await page.goto(`${base}/sales/invoices/new?contact_id=${contact}`)
    await expect(page.getByLabel('Pelanggan', { exact: true })).toHaveValue('CV Langganan')
    await what.first().fill('Jasa pasang')
    await price.first().fill(amount)
    // Enter adds a line and goes to it; Enter higher up only moves down.
    await price.first().press('Enter')
    await expect(what).toHaveCount(2)
    await what.first().press('Enter')
    await expect(what).toHaveCount(2)
    await what.nth(1).fill('Ongkos')
    await price.nth(1).fill('50000')
    await price.nth(1).press('Control+s')
    await expect(page).toHaveURL(/invoices\/[0-9a-f-]{36}$/)
  }

  await page.goto(`${base}/sales/invoices`)
  await page.getByRole('group', { name: 'Pilih semua' }).getByRole('checkbox').click()
  const bar = page.getByRole('region', { name: 'Baris terpilih' })
  await expect(bar).toContainText('2 dipilih')
  await bar.getByRole('button', { name: 'Terbitkan draf (2)' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('button', { name: 'Terbitkan' }).click()
  await expect(dialog.getByText('2 dari 2 berhasil.')).toBeVisible()
  await dialog.getByRole('button', { name: 'Tutup' }).last().click()
  await expect(bar).toBeHidden()

  await page.getByRole('group', { name: 'Pilih semua' }).getByRole('checkbox').click()
  await bar.getByRole('button', { name: 'Catat pembayaran (2)' }).click()
  await expect(page).toHaveURL(/sales\/payments\/new/)
  await expect(page.getByLabel(/Jumlah/).first()).toBeVisible()
  await page.keyboard.press('Control+s')
  await expect(page).toHaveURL(/sales\/payments\/[0-9a-f-]{36}$/)
  await page.goto(`${base}/sales/invoices?tab=paid`)
  await expect(page.getByText('CV Langganan')).toHaveCount(2)

  // The row menu acts on its row and does not open it.
  await page.getByRole('button', { name: /^Aksi untuk/ }).first().click()
  await page.getByRole('menuitem', { name: 'Duplikat' }).click()
  await expect(page).toHaveURL(/invoices\/new\?copy=/)

  // The order's discount comes along to its bill.
  const supplier = await addContact(page, base, 'CV Pemasok', true)
  await page.goto(`${base}/purchases/orders/new?supplier_id=${supplier}`)
  await expect(page.getByLabel('Supplier', { exact: true })).toHaveValue('CV Pemasok')
  await page.getByRole('radio', { name: 'Biaya' }).first().click()
  await page.getByPlaceholder(/akun/i).first().fill('6-1004')
  await expect(page.getByRole('option').first()).toBeVisible()
  await page.keyboard.press('Enter')
  await page.getByLabel('Keterangan').first().fill('Sewa')
  await page.getByLabel('Harga satuan').first().fill('1000000')
  await page.getByRole('radio', { name: 'Rp' }).click()
  await page.getByLabel('Diskon dokumen').last().fill('150000')
  await expect(page.getByText('Rp 850.000')).toBeVisible()
  await page.keyboard.press('Control+s')
  await expect(page).toHaveURL(/orders\/[0-9a-f-]{36}$/)
  const order = page.url().split('/').pop()!
  await page.goto(`${base}/purchases/bills/new?order_id=${order}`)
  await expect(page.getByLabel('Diskon dokumen').last()).toHaveValue('150.000')
  await expect(page.getByText('Rp 850.000')).toBeVisible()
})
