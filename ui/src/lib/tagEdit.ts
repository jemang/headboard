export interface TagIssue {
  tag: string
  message: string
}

/**
 * What is wrong with the tags in the device tag editor, before anything is
 * sent. Both cases are refused by the server, so the form says why up front:
 * a bare word is not a tag (Headscale tags are always "tag:<name>"), and a tag
 * nobody owns in the policy's tagOwners cannot be applied. `known` is the
 * declared tag list, undefined while the policy has not loaded (or this role
 * cannot read it); then only the prefix is checked.
 */
export function tagIssues(tags: string[], known: string[] | undefined): TagIssue[] {
  const issues: TagIssue[] = []
  for (const tag of tags) {
    if (!tag.startsWith('tag:') || tag === 'tag:') {
      const name = tag.replace(/^tag:/, '')
      issues.push({
        tag,
        message: name
          ? `"${tag}" is not a tag: Headscale tags are written tag:<name>, so a bare word is refused. Did you mean tag:${name}?`
          : '"tag:" needs a name after it.',
      })
    } else if (known && !known.includes(tag)) {
      issues.push({ tag, message: `${tag} is not declared in tagOwners, so Headscale refuses it. Declare it under Access control > Tags first.` })
    }
  }

  return issues
}

/** The tags the editor would save: the chips plus whatever is still typed. */
export function tagsToSave(tags: string[], draft: string): string[] {
  const t = draft.trim()

  return t && !tags.includes(t) ? [...tags, t] : tags
}
