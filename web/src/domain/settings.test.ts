import { execFileSync } from 'node:child_process'
import { chmodSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { afterAll, beforeAll, expect, it } from 'vitest'
import { settingsCommand } from './settings'

let folder = ''
beforeAll(() => {
  folder = mkdtempSync(join(tmpdir(), 'c8-command-'))
  writeFileSync(join(folder, 'kubectl'), '#!/bin/sh\nfor a; do printf "%s\\n" "$a" >> "$LOG"; done\ncase "$*" in *patch-file*) cat >> "$LOG"; echo >> "$LOG";; esac\n')
  chmodSync(join(folder, 'kubectl'), 0o755)
})
afterAll(() => rmSync(folder, { recursive: true }))

it.each(['bash', 'zsh'])('D-163: in %s the command asks for the secret and hands over every character as it is', (shell) => {
  const secret = `p~a's"s\\w%s$HOME\`id\`*{}ü`
  const settings = { C8_OIDC_NAME: `O'Neil & "Sons" $(id)`, C8_OIDC_SCOPES: null }
  const command = settingsCommand('client secret', 'C8_OIDC_CLIENT_SECRET', settings)
  expect(command).not.toContain('\n')
  const log = join(folder, shell)
  try {
    execFileSync(shell, ['-c', command], { input: `${secret}\n`, env: { ...process.env, PATH: `${folder}:${process.env.PATH}`, LOG: log } })
  } catch (error) {
    if (shell === 'zsh' && (error as NodeJS.ErrnoException).code === 'ENOENT') return
    throw error
  }
  const called = readFileSync(log, 'utf8').trimEnd().split('\n')
  expect(called.slice(0, 7)).toEqual(['-n', 'control8', 'patch', 'secret', 'control8-secrets', '--patch-file', '/dev/stdin'])
  const patch = JSON.parse(called[7]) as { data: Record<string, string> }
  expect(Buffer.from(patch.data.C8_OIDC_CLIENT_SECRET, 'base64').toString()).toBe(secret)
  expect(called.slice(8, 14)).toEqual(['-n', 'control8', 'patch', 'configmap', 'control8-config', '-p'])
  expect(JSON.parse(called[14])).toEqual({ data: settings })
  expect(called.slice(15)).toEqual(['-n', 'control8', 'rollout', 'restart', 'deployment/control8'])
})
