// Run with pi -e ./examples/extensions/notes.ts in an interactive session.
// Notes belong to the current branch and can appear in exported session files.
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent"

export default function notes(pi: ExtensionAPI) {
  const kind = "example.session-note"

  pi.registerCommand("note", {
    description: "Save a note or list the notes on this branch",
    handler: async (args, ctx) => {
      const text = args.trim()
      if (text) {
        pi.appendEntry(kind, { text })
        ctx.ui.notify("Note saved")
        return
      }

      const notes = ctx.sessionManager.getBranch().flatMap((entry) => {
        if (entry.type !== "custom" || entry.customType !== kind) return []
        const data = entry.data as { text?: string } | undefined
        return typeof data?.text === "string" ? [data.text] : []
      })
      ctx.ui.notify(notes.join("\n") || "No notes on this branch")
    },
  })
}
