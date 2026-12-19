type Value = number | null | undefined
export type Usage = {
  Gap?: boolean
  Measured?: number
  Calibration?: { At: number; Bytes: number; Local: number }
  From: number
  Until: number
  ResetDay: number
  Offset: number
  Mode: string
  ExpiryDays: number | null
  Upload: Value
  Download: Value
  Used: Value
  Forecast: Value
  Limit: number
  Minutes: number
  Expected: number
}
