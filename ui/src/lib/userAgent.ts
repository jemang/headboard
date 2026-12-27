/**
 * A User-Agent header read for a person: which browser, which system, what
 * kind of device. The header is self-reported and can be forged, so this is a
 * description of what the client said, shown beside the address in Activity,
 * never a control. Null when there is nothing to read (CLI, agents, old rows).
 */
export interface AgentInfo {
  /** "Chrome 131", "Safari 18", "curl 8.7"; "Unknown browser" when unrecognised. */
  browser: string
  /** "macOS", "Windows", "iOS 18.1", "Android 15", "Linux"; empty when unknown. */
  os: string
  device: 'Desktop' | 'Phone' | 'Tablet' | 'Tool'
}

const TOOLS: [RegExp, string][] = [
  [/curl\/([\d.]+)/i, 'curl'],
  [/Go-http-client\/([\d.]+)/i, 'Go client'],
  [/python-requests\/([\d.]+)/i, 'Python requests'],
  [/PostmanRuntime\/([\d.]+)/i, 'Postman'],
  [/Wget\/([\d.]+)/i, 'Wget'],
  [/headboard-agent\/?([\w.-]*)/i, 'Headboard agent'],
]

// Order matters: Edge, Opera and Samsung all also say "Chrome", and Chrome also says "Safari".
const BROWSERS: [RegExp, string][] = [
  [/Edg(?:e|A|iOS)?\/(\d+)/, 'Edge'],
  [/OPR\/(\d+)/, 'Opera'],
  [/SamsungBrowser\/(\d+)/, 'Samsung Internet'],
  [/(?:Firefox|FxiOS)\/(\d+)/, 'Firefox'],
  [/(?:Chrome|CriOS)\/(\d+)/, 'Chrome'],
  [/Version\/(\d+)[\d.]* .*Safari\//, 'Safari'],
]

function system(ua: string): string {
  const ios = /(iPhone|iPad|iPod).*? OS (\d+)(?:_(\d+))?/.exec(ua)
  if (ios) return `${ios[1] === 'iPad' ? 'iPadOS' : 'iOS'} ${ios[2]}${ios[3] && ios[3] !== '0' ? `.${ios[3]}` : ''}`

  const android = /Android (\d+)/.exec(ua)
  if (android) return `Android ${android[1]}`
  if (/Windows NT/.test(ua)) return 'Windows'
  if (/CrOS/.test(ua)) return 'ChromeOS'
  // Browsers freeze the macOS version at 10_15_7, so it is not worth showing.
  if (/Mac OS X|Macintosh/.test(ua)) return 'macOS'
  if (/Linux|X11/.test(ua)) return 'Linux'

  return ''
}

export function parseUserAgent(ua: string | undefined): AgentInfo | null {
  const text = (ua ?? '').trim()
  if (text === '') return null

  for (const [re, name] of TOOLS) {
    const m = re.exec(text)
    if (m) return { browser: m[1] ? `${name} ${m[1]}` : name, os: system(text), device: 'Tool' }
  }

  const hit = BROWSERS.map(([re, name]) => ({ m: re.exec(text), name })).find((b) => b.m)
  const phone = /iPhone|iPod/.test(text) || (/Android/.test(text) && /Mobile/.test(text))
  const tablet = /iPad/.test(text) || (/Android/.test(text) && !/Mobile/.test(text))

  return {
    browser: hit?.m ? `${hit.name} ${hit.m[1]}` : 'Unknown browser',
    os: system(text),
    device: phone ? 'Phone' : tablet ? 'Tablet' : 'Desktop',
  }
}

/** "Chrome 131 on macOS", or just the browser when the system is unknown. */
export function agentLabel(info: AgentInfo): string {
  return info.os ? `${info.browser} on ${info.os}` : info.browser
}
