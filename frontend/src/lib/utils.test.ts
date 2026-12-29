import { describe, expect, it } from 'vitest'
import { splitRepoPath } from './utils'

describe('splitRepoPath', () => {
  it('splits standard owner/repo paths', () => {
    expect(splitRepoPath('acme/core')).toEqual({ owner: 'acme', repo: 'core' })
    expect(splitRepoPath('  acme/core  ')).toEqual({ owner: 'acme', repo: 'core' })
  })

  it('splits GitLab nested subgroup paths using the last slash', () => {
    expect(splitRepoPath('group/sub/project')).toEqual({ owner: 'group/sub', repo: 'project' })
    expect(splitRepoPath('org/division/team/service')).toEqual({ owner: 'org/division/team', repo: 'service' })
  })

  it('rejects malformed or empty repository paths', () => {
    expect(splitRepoPath('')).toBeNull()
    expect(splitRepoPath('   ')).toBeNull()
    expect(splitRepoPath('noslash')).toBeNull()
    expect(splitRepoPath('/')).toBeNull()
    expect(splitRepoPath('/repo')).toBeNull()
    expect(splitRepoPath('owner/')).toBeNull()
    expect(splitRepoPath('group//repo')).toBeNull()
    expect(splitRepoPath('owner/repo with space')).toBeNull()
    expect(splitRepoPath('group /sub/repo')).toBeNull()
  })
})
