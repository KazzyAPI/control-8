/** Text as one word of a shell command, whatever is in it. */
const word = (text: string) => `'${text.replaceAll("'", `'\\''`)}'`

/**
 * Changes settings of Control 8 from a terminal (D-163). The secret goes straight into the cluster: Control 8 has no field for it. The
 * command is a single line, because a pasted second line would be read as the secret. A setting that is null is taken out.
 */
export const settingsCommand = (ask: string, secret: string, settings: Record<string, string | null>) =>
  [
    `printf 'Paste the ${ask}, then press Enter: '; read -rs C8_T;`,
    `printf '{"data":{"${secret}":"%s"}}' "$(printf %s "$C8_T" | base64 | tr -d '\\n')" |`,
    `kubectl -n control8 patch secret control8-secrets --patch-file /dev/stdin; unset C8_T;`,
    `kubectl -n control8 patch configmap control8-config -p ${word(JSON.stringify({ data: settings }))} &&`,
    `kubectl -n control8 rollout restart deployment/control8`,
  ].join(' ')
