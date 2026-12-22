// Shared by every form: unsaved work, saving and starting the next one, copying.
export const formId = {
  "form.unsaved.title": "Tinggalkan tanpa menyimpan?",
  "form.unsaved.body": "Isian yang belum disimpan akan hilang.",
  "form.unsaved.leave": "Tinggalkan",
  "form.unsaved.stay": "Lanjut mengisi",
  "form.saveAnother": "Simpan dan buat lagi",
  "form.issueAnother": "Terbitkan dan buat lagi",
  "form.savedNumber": "{number} disimpan",
  "form.duplicate": "Duplikat",
  "form.create": "Buat",
} as const

export const formEn: Record<keyof typeof formId, string> = {
  "form.unsaved.title": "Leave without saving?",
  "form.unsaved.body": "What you entered but didn't save will be lost.",
  "form.unsaved.leave": "Leave",
  "form.unsaved.stay": "Keep editing",
  "form.saveAnother": "Save and add another",
  "form.issueAnother": "Issue and add another",
  "form.savedNumber": "{number} saved",
  "form.duplicate": "Duplicate",
  "form.create": "Create",
}
