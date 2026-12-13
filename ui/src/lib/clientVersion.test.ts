import { describe, expect, it } from 'vitest'
import { clientVersionIssue, compareVersions, shortVersion } from './clientVersion'

describe('shortVersion', () => {
  it('drops the build suffix', () => {
    expect(shortVersion('1.106.4-t88274021a-g0d21e28df')).toBe('1.106.4')
  })

  it('leaves something that is not a version alone', () => {
    expect(shortVersion('dev')).toBe('dev')
  })
})

describe('compareVersions', () => {
  it('compares numerically, not as text', () => {
    expect(compareVersions('1.98.0', '1.106.4')).toBe(-1)
    expect(compareVersions('1.106.4-tabc', '1.106.4')).toBe(0)
  })

  it('sorts unknown versions last', () => {
    expect(compareVersions(undefined, '1.80.0')).toBe(1)
    expect(compareVersions('1.80.0', undefined)).toBe(-1)
  })
})

describe('clientVersionIssue', () => {
  it('flags 1.106+ on a Headscale before 0.29.8', () => {
    expect(clientVersionIssue('1.106.4-t88274021a', 'v0.29.3')).toMatchObject({ kind: 'peers', tone: 'danger' })
    expect(clientVersionIssue('1.110.0', '0.29.7')).toMatchObject({ kind: 'peers' })
  })

  it('accepts 1.106+ once Headscale is 0.29.8 or later', () => {
    expect(clientVersionIssue('1.106.4', 'v0.29.8')).toBeNull()
    expect(clientVersionIssue('1.106.4', 'v0.30.0-beta.1')).toBeNull()
  })

  it('accepts a client just below 1.106 on the old Headscale', () => {
    expect(clientVersionIssue('1.104.4', 'v0.29.3')).toBeNull()
  })

  it('warns about clients below 1.80 on any Headscale', () => {
    expect(clientVersionIssue('1.78.1', 'v0.29.3')).toMatchObject({ kind: 'old', tone: 'warn' })
    expect(clientVersionIssue('1.78.1', 'v0.29.8')).toMatchObject({ kind: 'old' })
    expect(clientVersionIssue('1.80.0', 'v0.29.3')).toBeNull()
  })

  it('raises nothing on unknown versions', () => {
    expect(clientVersionIssue(undefined, 'v0.29.3')).toBeNull()
    expect(clientVersionIssue('1.106.4', '')).toBeNull()
  })
})
