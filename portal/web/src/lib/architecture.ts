import type { ArchEdge } from "./api";

export function edgeTouches(edge: ArchEdge, nodeId: string): boolean {
  return edge.from === nodeId || edge.to === nodeId;
}

export function neighborIds(edges: ArchEdge[], nodeId: string): Set<string> {
  const neighbors = new Set<string>();
  for (const edge of edges) {
    if (edge.from === nodeId) neighbors.add(edge.to);
    else if (edge.to === nodeId) neighbors.add(edge.from);
  }
  return neighbors;
}
