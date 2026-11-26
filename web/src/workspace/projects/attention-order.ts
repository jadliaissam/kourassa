// The order of the project lists (PX-T06): projects needing action, then those
// with unread messages only, then the rest; the server's order within each.
interface Attended {
  attention: { needs_action: boolean; unread: number }
}

const rank = ({ attention }: Attended) => (attention.needs_action ? 0 : attention.unread > 0 ? 1 : 2)

export const byAttention = <T extends Attended>(items: T[]): T[] => [...items].sort((a, b) => rank(a) - rank(b))
