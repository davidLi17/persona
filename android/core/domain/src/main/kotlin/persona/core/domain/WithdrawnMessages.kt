package persona.core.domain

import persona.core.contracts.Item

/** Transcript visibility needed when selecting messages for export. */
object WithdrawnMessages {
    fun entryPrefix(itemId: String): String = itemId.substringBefore('#')

    /**
     * All item IDs belonging to withdrawn messages in [items], including both items directly marked `withdrawn = true`
     * and any user items sharing the same `#` entry prefix as a withdrawn item.
     */
    fun hiddenItemIds(items: List<Item>): Set<String> {
        if (items.none { it.withdrawn }) return emptySet()
        val withdrawnEntries = HashSet<String>()
        val ids = HashSet<String>()
        for (item in items) {
            if (!item.withdrawn) continue
            ids += item.id
            if ('#' in item.id) withdrawnEntries += entryPrefix(item.id)
        }
        if (withdrawnEntries.isNotEmpty()) {
            for (item in items) {
                if (item.role == "user" && '#' in item.id && entryPrefix(item.id) in withdrawnEntries) {
                    ids += item.id
                }
            }
        }
        return ids
    }

}
