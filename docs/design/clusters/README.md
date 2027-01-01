# Clusters by region: Overview, Instances and Nodes

Design reference for the screens that show clusters (PR #492): the Overview, the Instances list and a cluster's Nodes page, with instances grouped by the region they serve.

These are static mockups in plain HTML and CSS, not application code. Open any `.html` file in a browser; the pages link to each other. All data is demo data.

| Screen | Mockup | Desktop | Mobile |
| --- | --- | --- | --- |
| Overview | [overview.html](overview.html) | [1440 px](screenshots/overview-desktop.png) | [390 px](screenshots/overview-mobile.png) |
| Instances, cards (default view) | [instances.html](instances.html) | [1440 px](screenshots/instances-desktop.png) | [390 px](screenshots/instances-mobile.png) |
| Instances, table view | [instances-table.html](instances-table.html) | [1440 px](screenshots/instances-table-desktop.png) | [390 px](screenshots/instances-table-mobile.png) |
| A cluster's nodes | [nodes.html](nodes.html) | [1440 px](screenshots/nodes-desktop.png) | [390 px](screenshots/nodes-mobile.png) |

![Overview](screenshots/overview-desktop.png)

## Decisions

- **One grouping at a time: departments or regions.** The super admin chooses which in the settings, for the whole dashboard; departments are the default. An instance belongs to one department and to one region, of which the screens show the one chosen. The city is a detail of the regions, not shown with the departments. This replaces "regions are the only grouping", which the mockups were drawn with: see [the spec](../../spec-regroupement-clusters.md). Where a mockup says "region", read "department" when that is the grouping chosen.
- **Grouped by default**, with a switch to a flat list ("By department" or "By region" / "All instances") on the Overview and the Instances page.
- **No alert banners on the Overview.** A problem is shown where it is: on its instance card (state badge plus a one-line cause), in the rings, and in the region header ("1 needs attention").
- **Instances show as horizontal cards**, one per line, columns aligned from card to card. A "Cards / Table" switch keeps the table for long lists.
- **A cluster's nodes are cards in the same design**: the control plane first (marked "Reference"), then data planes by name. A failing node carries its diagnosis inside its card, with "Check now" and "Disable".
- **The identity does not change**: APISIX red, DM Sans for text, Outfit for headings, JetBrains Mono for addresses only, Material Symbols outline icons (already in the app).

## Rules

- **State is always an icon and a word** (Healthy, Degraded, Unreachable, Config drift, Not checked), never colour alone.
- **Red is for the primary action, the current selection and the active nav.** Status reds are separate (`--bad`).
- **The primary button fill is `#CC2E2E`, not the brand `#F8423F`**: white on `#F8423F` is 3.6:1, under WCAG AA (4.5:1). `#CC2E2E` is shade 8 of the app's Mantine `apisix-red` scale.
- **Numbers use tabular figures.** The Overview rings and counts must add up to the cards shown (for example "10/11 answering" counts every node, control planes included).
- **Every card is one link** (to the instance or node), while its node pills and buttons stay separate targets.
- **Mobile**: below 900 px the side nav becomes a menu button, the three Overview panels stack, and each horizontal card folds into a block.

## Tokens

From `styles.css`; most already exist in the app theme (`src/styles/global.css`, `src/main.tsx`).

| Token | Value | Use |
| --- | --- | --- |
| `--brand` | `#F8423F` | logo, active nav text |
| `--brand-fill` | `#CC2E2E` | primary button fill |
| `--brand-ink` | `#B32626` | primary hover, "Current" pill text |
| `--bg` | `#F7F8FA` | page ground |
| `--ink` / `--ink-2` / `--ink-3` | `#1A1D21` / `#4F5661` / `#6B7280` | text, secondary, captions |
| `--line` / `--line-2` | `#E4E7EB` / `#EEF0F3` | card border, inner dividers |
| `--ok` / `--warn` / `--bad` | `#1F7A3D` / `#8A5300` / `#B42318` | state text |
| Ring and legend | `#34A853` / `#E9A23B` / `#DC4C40` | healthy / degraded or drift / unreachable |
| Resource bars | `#CC2E2E` / `#F08B7E` / `#F8C9C1` | routes / services / upstreams |
| Card radius | 16 px | cards and panels; 10 px for buttons and inputs |

## Components to build

| Component | Where | Notes |
| --- | --- | --- |
| Horizontal card | Overview, Instances, Nodes | CSS grid with fixed column widths so columns line up across cards; hover lifts by 1 px with a soft shadow; amber tint when degraded, pink when unreachable |
| Kind avatar | every card | 42 px rounded square, neutral grey, icon by kind: `hub` decoupled cluster, `lan` standard cluster, `dns` single gateway |
| State badge | every card | tinted pill, icon plus word |
| Node pill | Overview and Instances cards | icon plus node name, links to the node on the Nodes page |
| Health ring | Overview, Nodes | donut with a centre figure ("4/5 healthy") and a legend with counts |
| Resources by region | Overview | one stacked bar per region (routes, services, upstreams), totals above |
| Region header | Overview, Instances | name, city, instance count, "N needs attention" |
| Add row | Instances | dashed full-width row at the end of each region: "Add an instance in Europe West" |
