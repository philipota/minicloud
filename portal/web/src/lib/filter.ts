import type { Service } from "./api";

export type ServiceStatusFilter = "all" | "up" | "down" | "unknown";

export interface ServiceFilterState {
  query: string;
  category: string;
  status: ServiceStatusFilter;
}

export function serviceSearchText(service: Service): string {
  return [service.name, service.description ?? "", service.category ?? "", (service.tags ?? []).join(" ")]
    .join(" ")
    .toLowerCase();
}

function statusOf(service: Service, healthById: Record<string, string | undefined>): ServiceStatusFilter {
  const value = healthById[service.id];
  return value === "up" || value === "down" || value === "unknown" ? value : "unknown";
}

function priority(status: ServiceStatusFilter): number {
  if (status === "down") return 0;
  if (status === "unknown") return 1;
  return 2;
}

export function filterAndSortServices(
  services: Service[],
  filter: ServiceFilterState,
  healthById: Record<string, string | undefined>,
): Service[] {
  const query = filter.query.trim().toLowerCase();
  const category = filter.category.trim().toLowerCase();
  return services
    .filter((service) => {
      if (query && !serviceSearchText(service).includes(query)) return false;
      if (category && (service.category ?? "").toLowerCase() !== category) return false;
      if (filter.status !== "all" && statusOf(service, healthById) !== filter.status) return false;
      return true;
    })
    .sort((a, b) => {
      const pa = priority(statusOf(a, healthById));
      const pb = priority(statusOf(b, healthById));
      if (pa !== pb) return pa - pb;
      return a.name.localeCompare(b.name, "fr", { sensitivity: "base" });
    });
}
