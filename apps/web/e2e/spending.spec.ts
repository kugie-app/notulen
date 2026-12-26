import { expect, test } from '@playwright/test'

/**
 * Reimbursements, purchase requests and budgets, in one account because
 * sign-ups are rate limited. A sole owner's own request has nobody else to
 * ask, so it is approved when sent. That covers the forms, the automatic
 * journal, the payment and the order without email or file storage.
 */
test('reimburse, ask for a purchase, set a budget', async ({ page }) => {
  await page.goto('/auth/sign-up')
  await page.getByLabel(/Nama Anda|Your name/).fill('Uji Reimburse')
  await page.getByLabel(/^Email$/).fill(`rmb-${Date.now()}@example.test`)
  await page.getByLabel(/Kata sandi|Password/).fill('rahasia-sekali-123')
  await page.getByLabel(/Nama usaha|Business name/).fill('Toko Uji Reimburse')
  await page.getByRole('button', { name: /Buat akun|Create account/ }).click()
  await expect(page).toHaveURL(/\/b\/[0-9a-f-]{36}/, { timeout: 20_000 })

  await test.step('send a reimbursement, then record its payment', async () => {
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

  await test.step('ask for a purchase, then find its order', async () => {
    await page.getByRole('link', { name: 'Permintaan beli', exact: true }).click()
    await expect(page.getByRole('heading', { name: 'Permintaan beli', exact: true })).toBeVisible()
    await page.keyboard.press('n')
    await expect(page).toHaveURL(/purchase-requests\/edit/)

    const line = page.locator('[data-line]').first()
    await line.getByLabel('Barang atau jasa').fill('Kursi kantor')
    await line.getByRole('button', { name: 'Pilih kategori' }).click()
    await page.getByRole('option', { name: 'Perlengkapan' }).click()
    await line.getByLabel('Jumlah').fill('2')
    await line.getByLabel('Harga satuan').fill('750000')
    await expect(page.getByText('Rp 1.500.000')).toBeVisible()

    // Sending too early points at what is missing.
    await page.getByRole('button', { name: /Kirim untuk disetujui/ }).first().click()
    await expect(page.getByText('Wajib diisi.').first()).toBeVisible()
    await page.getByRole('combobox', { name: 'Supplier' }).fill('CV Mebel Uji')
    await page.getByRole('option', { name: /CV Mebel Uji/ }).click()
    await page.getByLabel('Kenapa dibutuhkan?').fill('Dua orang baru mulai Januari')
    await expect(page.getByText('Tersimpan otomatis')).toBeVisible()

    // The draft survives a reload, then goes out with the keyboard.
    await page.reload()
    await expect(page.getByLabel('Kenapa dibutuhkan?')).toHaveValue('Dua orang baru mulai Januari')
    await page.keyboard.press('ControlOrMeta+Enter')
    await page.getByRole('link', { name: 'Buka PO' }).click()
    await expect(page).toHaveURL(/purchases\/orders\//)
    await expect(page.getByText(/dibuat dari permintaan yang disetujui/)).toBeVisible()
    await expect(page.getByText('CV Mebel Uji')).toBeVisible()
  })

  await test.step('budgets ask for departments first, then keep what was set', async () => {
    await page.getByRole('link', { name: 'Anggaran', exact: true }).click()
    await page.getByRole('link', { name: 'Tambah departemen' }).click()
    await page.getByRole('button', { name: 'Tambah departemen' }).first().click()
    await page.getByLabel('Nama departemen').fill('Gudang')
    await page.getByRole('dialog').getByRole('button', { name: 'Simpan' }).click()
    await expect(page.getByText('Departemen tersimpan')).toBeVisible()

    await page.goto(page.url().replace(/settings\/departments.*/, 'budgets'))
    await expect(page.getByText('Belum ada anggaran')).toBeVisible()
    await page.keyboard.press('e')
    await page.getByLabel('Gudang, Transportasi').fill('2000000')
    await page.keyboard.press('ControlOrMeta+s')
    await expect(page.getByText('Anggaran tersimpan')).toBeVisible()
    // It also counts next month.
    await page.keyboard.press('ArrowRight')
    await expect(page.getByText('Transportasi')).toBeVisible()
    await expect(page.getByText('Rp 2.000.000').first()).toBeVisible()
  })
})
