// "Perlu tindakan" action center (PRO-2002). Indonesian is the source of truth; en must have the same keys.

export const actionsId = {
  "error.must_be_future": "Tanggal harus setelah hari ini.",
}

export const actionsEn: Record<keyof typeof actionsId, string> = {
  "error.must_be_future": "The date must be after today.",
}
