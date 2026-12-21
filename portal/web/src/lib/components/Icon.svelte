<script lang="ts">
  let { name, size = 18, label }: { name: string; size?: number; label?: string } = $props();

  const icons: Record<string, string[]> = {
    overview: ["M4 4h6v6H4z", "M14 4h6v6h-6z", "M4 14h6v6H4z", "M14 14h6v6h-6z"],
    services: ["M4 5h16v5H4z", "M4 14h16v5H4z", "M7 7.5h.01", "M7 16.5h.01"],
    architecture: ["M12 3v4", "M12 17v4", "M4 7h4", "M16 7h4", "M4 17h4", "M16 17h4", "M8 7h8v10H8z"],
    account: ["M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8z", "M4 21a8 8 0 0 1 16 0"],
    users: ["M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2", "M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8z", "M22 21v-2a4 4 0 0 0-3-3.87", "M16 3.13a4 4 0 0 1 0 7.75"],
    shield: ["M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z"],
    sun: ["M12 4V2", "M12 22v-2", "M4.9 4.9 3.5 3.5", "M20.5 20.5l-1.4-1.4", "M4 12H2", "M22 12h-2", "M4.9 19.1l-1.4 1.4", "M20.5 3.5l-1.4 1.4", "M12 16a4 4 0 1 0 0-8 4 4 0 0 0 0 8z"],
    moon: ["M20 14.5A8 8 0 0 1 9.5 4 8.5 8.5 0 1 0 20 14.5z"],
    refresh: ["M20 7v5h-5", "M4 17v-5h5", "M6.1 8a7 7 0 0 1 11.4-1L20 12", "M4 12l2.5 5a7 7 0 0 0 11.4-1"],
    search: ["M11 19a8 8 0 1 0 0-16 8 8 0 0 0 0 16z", "M21 21l-4.3-4.3"],
    menu: ["M4 6h16", "M4 12h16", "M4 18h16"],
    x: ["M6 6l12 12", "M18 6 6 18"],
    "chevron-right": ["M9 18l6-6-6-6"],
    "chevron-down": ["M6 9l6 6 6-6"],
    external: ["M14 4h6v6", "M10 14 20 4", "M20 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1h5"],
    copy: ["M9 9h10v10H9z", "M5 15H4a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v1"],
    play: ["M7 4l13 8-13 8z"],
    restart: ["M20 7v5h-5", "M4 17v-5h5", "M5.5 8.5A7.5 7.5 0 0 1 19 12", "M4 12a7.5 7.5 0 0 0 13.5 3.5"],
    reload: ["M20 11a8 8 0 0 0-14-4L4 9", "M4 4v5h5", "M4 13a8 8 0 0 0 14 4l2-2", "M20 20v-5h-5"],
    stop: ["M6 6h12v12H6z"],
    "alert-triangle": ["M12 3 2.5 20h19z", "M12 9v5", "M12 17.5h.01"],
    "alert-circle": ["M12 22a10 10 0 1 0 0-20 10 10 0 0 0 0 20z", "M12 8v5", "M12 16.5h.01"],
    check: ["M20 6 9 17l-5-5"],
    info: ["M12 22a10 10 0 1 0 0-20 10 10 0 0 0 0 20z", "M12 11v5", "M12 7.5h.01"],
    help: ["M12 22a10 10 0 1 0 0-20 10 10 0 0 0 0 20z", "M9.5 9a2.5 2.5 0 1 1 4.2 1.8c-.9.7-1.7 1.2-1.7 2.7", "M12 17.5h.01"],
    clock: ["M12 22a10 10 0 1 0 0-20 10 10 0 0 0 0 20z", "M12 6v6l4 2"],
    cpu: ["M7 7h10v10H7z", "M9 3v4", "M15 3v4", "M9 17v4", "M15 17v4", "M3 9h4", "M3 15h4", "M17 9h4", "M17 15h4"],
    database: ["M4 6c0-1.7 3.6-3 8-3s8 1.3 8 3-3.6 3-8 3-8-1.3-8-3z", "M4 6v6c0 1.7 3.6 3 8 3s8-1.3 8-3V6", "M4 12v6c0 1.7 3.6 3 8 3s8-1.3 8-3v-6"],
    terminal: ["M4 5h16v14H4z", "M8 10l3 2-3 2", "M13 15h4"],
    code: ["M8 9l-4 3 4 3", "M16 9l4 3-4 3", "M14 5l-4 14"],
    logout: ["M10 4H5a1 1 0 0 0-1 1v14a1 1 0 0 0 1 1h5", "M15 16l4-4-4-4", "M19 12H9"],
    "arrow-left": ["M19 12H5", "M12 19l-7-7 7-7"],
    "arrow-right": ["M5 12h14", "M12 5l7 7-7 7"],
    command: ["M9 6a3 3 0 1 0-3 3h12a3 3 0 1 0-3-3v12a3 3 0 1 0 3-3H6a3 3 0 1 0 3 3z"],
    lock: ["M6 11h12v9H6z", "M8 11V8a4 4 0 0 1 8 0v3"],
    list: ["M8 6h12", "M8 12h12", "M8 18h12", "M4 6h.01", "M4 12h.01", "M4 18h.01"],
    grid: ["M4 4h6v6H4z", "M14 4h6v6h-6z", "M4 14h6v6H4z", "M14 14h6v6h-6z"],
    disk: ["M4 6h16v12H4z", "M7 10h.01", "M7 14h.01", "M11 14h5"],
    activity: ["M3 12h4l2.5-7 4 14 2.5-7H21"],
    plus: ["M12 5v14", "M5 12h14"],
    minus: ["M5 12h14"],
    reset: ["M4 4v6h6", "M20 20v-6h-6", "M5.5 9A8 8 0 0 1 19 8l1 4", "M18.5 15A8 8 0 0 1 5 16l-1-4"],
    filter: ["M4 5h16l-6 7v6l-4 2v-8z"],
  };
</script>

<svg
  xmlns="http://www.w3.org/2000/svg"
  viewBox="0 0 24 24"
  width={size}
  height={size}
  fill="none"
  stroke="currentColor"
  stroke-width="1.8"
  stroke-linecap="round"
  stroke-linejoin="round"
  role={label ? "img" : undefined}
  aria-label={label}
  aria-hidden={label ? undefined : "true"}
>
  {#each icons[name] ?? icons.info as d}
    <path d={d} />
  {/each}
</svg>
