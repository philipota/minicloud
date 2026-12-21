import { describe, expect, it } from "vitest";
import type { Service } from "./api";
import { filterAndSortServices, serviceSearchText } from "./filter";

const services: Service[] = [
  { id: "git", name: "Git & CI", description: "Dépôts Git", category: "Collaboration", tags: ["code", "ci"] },
  { id: "auth", name: "Identité", description: "SSO Authelia", category: "Plateforme", tags: ["iam", "sso"] },
  { id: "dns", name: "DNS", description: "Résolution interne", category: "Réseau", tags: ["dns"] },
];

describe("service filtering and ordering", () => {
  it("builds a searchable text including category and tags", () => {
    expect(serviceSearchText(services[0])).toBe("git & ci dépôts git collaboration code ci");
  });

  it("filters by query, category, and health status", () => {
    expect(filterAndSortServices(services, { query: "code", category: "", status: "all" }, {}).map((s) => s.id)).toEqual(["git"]);
    expect(filterAndSortServices(services, { query: "", category: "Réseau", status: "all" }, {}).map((s) => s.id)).toEqual(["dns"]);
    expect(filterAndSortServices(services, { query: "", category: "", status: "down" }, { git: "down", auth: "up", dns: "unknown" }).map((s) => s.id)).toEqual(["git"]);
  });

  it("orders attention first: down, unknown, up, then by name", () => {
    const health = { git: "up", auth: "down", dns: "unknown" };
    expect(filterAndSortServices(services, { query: "", category: "", status: "all" }, health).map((s) => s.id)).toEqual(["auth", "dns", "git"]);
  });

  it("handles empty query and missing health as unknown", () => {
    const sorted = filterAndSortServices(services, { query: "", category: "", status: "unknown" }, {});
    expect(sorted.map((s) => s.id)).toEqual(["dns", "git", "auth"]);
  });
});
