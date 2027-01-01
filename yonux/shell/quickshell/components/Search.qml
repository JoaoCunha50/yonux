pragma Singleton
import QtQuick
import Quickshell

Singleton {
    function filter(items: var, rawQuery: string, describe: var, tieBreak: var): var {
        const query = String(rawQuery ?? "").trim().toLowerCase();
        const matches = [];

        for (let index = 0; index < items.length; index++) {
            const item = items[index];
            const description = describe(item) ?? {};
            const primary = String(description.primary ?? "").toLowerCase();
            const secondaryFields = Array.isArray(description.secondary) ? description.secondary : [description.secondary];
            const secondary = secondaryFields.map(value => String(value ?? "")).join(" ").toLowerCase();
            const rank = matchRank(primary, secondary, query);
            if (rank >= 0)
                matches.push({ item, rank, index });
        }

        matches.sort((a, b) => a.rank - b.rank || tieBreak(a.item, b.item) || a.index - b.index);
        return matches.map(match => match.item);
    }

    function matchRank(primary: string, secondary: string, query: string): int {
        if (query === "" || primary.startsWith(query))
            return 0;
        if (primary.split(/[\s\-_.]+/).some(word => word.startsWith(query)))
            return 1;
        if (primary.includes(query))
            return 2;
        return secondary.includes(query) ? 3 : -1;
    }
}
