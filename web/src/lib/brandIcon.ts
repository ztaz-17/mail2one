/** Готовит квадратную иконку 128×128 из выбранной картинки. */
export async function brandIconFromFile(file: File): Promise<string> {
  const allowed = ['image/png', 'image/jpeg', 'image/webp', 'image/gif']
  if (!allowed.includes(file.type)) throw new Error('icon-type')
  if (file.size > 8 * 1024 * 1024) throw new Error('icon-size')
  const bitmap = await createImageBitmap(file)
  try {
    const side = Math.min(bitmap.width, bitmap.height)
    const canvas = document.createElement('canvas')
    canvas.width = 128
    canvas.height = 128
    const context = canvas.getContext('2d')
    if (!context) throw new Error('icon-canvas')
    context.drawImage(
      bitmap,
      (bitmap.width - side) / 2,
      (bitmap.height - side) / 2,
      side,
      side,
      0,
      0,
      128,
      128
    )
    return canvas.toDataURL('image/png')
  } finally {
    bitmap.close()
  }
}
