import qrcode from 'qrcode-generator'
import styles from './QrCode.module.css'

type Props = { value: string; label: string }

const quietZone = 4 // modules of empty border that scanners need

/** Draws a QR code in the browser. The value never leaves the page. */
export function QrCode({ value, label }: Props) {
  const qr = qrcode(0, 'M') // type 0: the smallest size that fits
  qr.addData(value)
  qr.make()
  const size = qr.getModuleCount()
  let path = ''
  for (let row = 0; row < size; row++) {
    for (let col = 0; col < size; col++) {
      if (qr.isDark(row, col)) {
        path += `M${col + quietZone} ${row + quietZone}h1v1h-1z`
      }
    }
  }
  const side = size + 2 * quietZone
  return (
    <svg
      className={styles.qr}
      viewBox={`0 0 ${side} ${side}`}
      role="img"
      aria-label={label}
      shapeRendering="crispEdges"
    >
      <rect width={side} height={side} className={styles.light} />
      <path d={path} className={styles.dark} />
    </svg>
  )
}
