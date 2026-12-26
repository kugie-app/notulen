import { expect, test } from '@playwright/test'

/**
 * A sole owner's own request has nobody else to ask, so it is approved when
 * sent. That covers the form, the automatic journal and the payment without
 * email or file storage.
 */
test('send a reimbursement, then record its payment', async ({ page }) => {
  await page.goto('/auth/sign-up')
  await page.getByLabel(/Nama Anda|Your name/).fill('Uji Reimburse')
  await page.getByLabel(/^Email$/).fill(`rmb-${Date.now()}@example.test`)
  await page.getByLabel(/Kata sandi|Password/).fill('rahasia-sekali-123')
  await page.getByLabel(/Nama usaha|Business name/).fill('Toko Uji Reimburse')
  await page.getByRole('button', { name: /Buat akun|Create account/ }).click()
  await expect(page).toHaveURL(/\/b\/[0-9a-f-]{36}/, { timeout: 20_000 })

  await page.getByRole('link', { name: 'Reimburse', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Reimburse', exact: true })).toBeVisible()
  await page.keyboard.press('n')
  await expect(page).toHaveURL(/reimbursements\/edit/)

  // Sending too early points at what is missing.
  const line = page.locator('[data-line]').first()
  await line.getByLabel('Keterangan').fill('Parkir')
  await page.getByRole('button', { name: /Kirim untuk disetujui/ }).first().click()
  await expect(page.getByText('Wajib diisi.').first()).toBeVisible()

  await page.getByLabel('Untuk keperluan apa?').fill('Antar barang')
  await line.getByRole('button', { name: 'Kategori' }).click()
  await page.getByRole('option', { name: 'Transportasi' }).click()
  await line.getByLabel('Jumlah di struk').fill('20000')
  await line.getByPlaceholder('Kenapa tidak ada struk?').fill('Parkir pinggir jalan')
  await expect(page.getByText('Tersimpan otomatis')).toBeVisible()

  // The draft survives a reload, then goes out with the keyboard.
  await page.reload()
  await expect(page.getByLabel('Untuk keperluan apa?')).toHaveValue('Antar barang')
  await page.keyboard.press('ControlOrMeta+Enter')
  await expect(page.getByText('Jurnal otomatis')).toBeVisible()
  await expect(page.getByText('2-1401 Utang Reimburse Karyawan')).toBeVisible()

  await page.getByRole('button', { name: /^Bayar Rp/ }).click()
  await page.getByRole('combobox').last().click()
  await page.getByRole('option').first().click()
  await page.getByRole('button', { name: /Tandai 1 orang/ }).click()
  await expect(page.getByText('Pembayaran dicatat')).toBeVisible()
  await expect(page.getByText('Tidak ada yang perlu dibayar')).toBeVisible()
})
