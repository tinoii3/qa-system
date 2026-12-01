
export const DISPLAY_TZ = 'Asia/Bangkok'
export const DISPLAY_TZ_LABEL = 'เวลาไทย (UTC+07:00)'

const fmt = (withSeconds: boolean) =>
  new Intl.DateTimeFormat('th-TH-u-ca-gregory', {
    timeZone: DISPLAY_TZ,
    day: 'numeric',
    month: 'short',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    second: withSeconds ? '2-digit' : undefined,
    hourCycle: 'h23',
  })

export function formatThaiDateTime(iso: string, withSeconds = false): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  const p = Object.fromEntries(fmt(withSeconds).formatToParts(d).map((x) => [x.type, x.value]))
  const time = withSeconds ? `${p.hour}:${p.minute}:${p.second}` : `${p.hour}:${p.minute}`
  return `${p.day} ${p.month} ${p.year} เวลา ${time}`
}
