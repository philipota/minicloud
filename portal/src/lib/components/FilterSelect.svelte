<script lang="ts">
  import { tick } from "svelte";

  type FilterOption = { value: any; label: string; keywords?: string };

  const generatedId = $props.id();
  let {
    value = $bindable(),
    options = [],
    id = generatedId,
    ariaLabel = "",
    placeholder = "Sélectionner…",
    disabled = false,
    class: className = "",
    onchange,
  }: {
    value?: any;
    options: FilterOption[];
    id?: string;
    ariaLabel?: string;
    placeholder?: string;
    disabled?: boolean;
    class?: string;
    onchange?: (value: any) => void;
  } = $props();

  let open = $state(false);
  let filter = $state("");
  let activeIndex = $state(-1);
  let menuStyle = $state("");
  let triggerEl: HTMLButtonElement | undefined = $state();
  let filterEl: HTMLInputElement | undefined = $state();
  let containerEl: HTMLDivElement | undefined = $state();
  let menuEl: HTMLDivElement | undefined = $state();

  const listboxId = $derived(`${id}-listbox`);
  const filterId = $derived(`${id}-filter`);

  function normalize(value: unknown): string {
    return String(value ?? "")
      .normalize("NFD")
      .replace(/[\u0300-\u036f]/g, "")
      .toLowerCase()
      .trim();
  }

  const selected = $derived(options.find((option) => option.value === value));
  const selectedLabel = $derived(selected ? selected.label : (value === "" || value === null || value === undefined ? "" : String(value)));
  const filtered = $derived.by(() => {
    const query = normalize(filter);
    if (!query) return options;
    return options.filter((option) => normalize([option.label, option.keywords, option.value].filter((part) => part !== undefined && part !== null).join(" ")).includes(query));
  });
  const activeId = $derived(activeIndex >= 0 && filtered[activeIndex] ? `${listboxId}-opt-${activeIndex}` : undefined);

  function positionMenu() {
    if (!triggerEl || typeof window === "undefined") return;
    const rect = triggerEl.getBoundingClientRect();
    const margin = 8;
    const width = Math.min(Math.max(rect.width, 200), window.innerWidth - margin * 2);
    const left = Math.max(margin, Math.min(rect.left, window.innerWidth - width - margin));
    const desiredHeight = 330;
    const spaceBelow = window.innerHeight - rect.bottom - margin;
    const spaceAbove = rect.top - margin;
    if (spaceBelow >= 200 || spaceBelow >= spaceAbove) {
      const maxHeight = Math.max(160, Math.min(desiredHeight, spaceBelow));
      menuStyle = `left:${Math.round(left)}px; top:${Math.round(rect.bottom + 4)}px; width:${Math.round(width)}px; max-height:${Math.round(maxHeight)}px;`;
    } else {
      const maxHeight = Math.max(160, Math.min(desiredHeight, spaceAbove - 4));
      menuStyle = `left:${Math.round(left)}px; bottom:${Math.round(window.innerHeight - rect.top + 4)}px; width:${Math.round(width)}px; max-height:${Math.round(maxHeight)}px;`;
    }
  }

  async function scrollActiveIntoView() {
    await tick();
    const list = menuEl?.querySelector<HTMLElement>(".filter-select-list");
    if (!list || activeIndex < 0) return;
    const node = list.querySelectorAll<HTMLElement>("[role='option']")[activeIndex];
    node?.scrollIntoView({ block: "nearest" });
  }

  async function openMenu() {
    if (disabled || open) return;
    open = true;
    filter = "";
    activeIndex = -1;
    positionMenu();
    await tick();
    positionMenu();
    const selectedIndex = filtered.findIndex((option) => option.value === value);
    activeIndex = selectedIndex >= 0 ? selectedIndex : (filtered.length ? 0 : -1);
    filterEl?.focus();
    void scrollActiveIntoView();
  }

  function closeMenu(refocus = false) {
    if (!open) return;
    open = false;
    filter = "";
    activeIndex = -1;
    if (refocus) void tick().then(() => triggerEl?.focus());
  }

  function toggleMenu() {
    if (open) closeMenu();
    else void openMenu();
  }

  function moveActive(delta: number) {
    if (!filtered.length) {
      activeIndex = -1;
      return;
    }
    if (activeIndex < 0) activeIndex = delta > 0 ? 0 : filtered.length - 1;
    else activeIndex = (activeIndex + delta + filtered.length) % filtered.length;
    void scrollActiveIntoView();
  }

  function selectOption(option: FilterOption) {
    const changed = value !== option.value;
    value = option.value;
    if (changed) onchange?.(option.value);
    closeMenu();
    triggerEl?.focus();
  }

  function handleFilterInput(event: Event) {
    filter = (event.currentTarget as HTMLInputElement).value;
    activeIndex = filtered.length ? 0 : -1;
    const list = menuEl?.querySelector<HTMLElement>(".filter-select-list");
    if (list) list.scrollTop = 0;
  }

  function triggerKeydown(event: KeyboardEvent) {
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();
      if (!open) void openMenu();
    } else if (event.key === "Escape" && open) {
      event.preventDefault();
      closeMenu();
    }
  }

  function menuKeydown(event: KeyboardEvent) {
    if (event.key === "ArrowDown") {
      event.preventDefault();
      moveActive(1);
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      moveActive(-1);
    } else if (event.key === "Home") {
      event.preventDefault();
      if (filtered.length) activeIndex = 0;
      void scrollActiveIntoView();
    } else if (event.key === "End") {
      event.preventDefault();
      if (filtered.length) activeIndex = filtered.length - 1;
      void scrollActiveIntoView();
    } else if (event.key === "Enter") {
      event.preventDefault();
      const option = filtered[activeIndex];
      if (option) selectOption(option);
    } else if (event.key === "Escape") {
      event.preventDefault();
      closeMenu(true);
    } else if (event.key === "Tab") {
      closeMenu();
    }
  }

  $effect(() => {
    if (!open) return;
    const updatePosition = () => positionMenu();
    const onPointerDown = (event: PointerEvent) => {
      const target = event.target as Node | null;
      if (target && (containerEl?.contains(target) || menuEl?.contains(target))) return;
      closeMenu();
    };
    window.addEventListener("resize", updatePosition);
    window.addEventListener("scroll", updatePosition, true);
    document.addEventListener("pointerdown", onPointerDown, true);
    return () => {
      window.removeEventListener("resize", updatePosition);
      window.removeEventListener("scroll", updatePosition, true);
      document.removeEventListener("pointerdown", onPointerDown, true);
    };
  });
</script>

<div class={["filter-select", className].filter(Boolean).join(" ")} bind:this={containerEl}>
  <button
    type="button"
    {id}
    bind:this={triggerEl}
    class="filter-select-trigger"
    aria-haspopup="listbox"
    aria-expanded={open}
    aria-controls={open ? listboxId : undefined}
    aria-label={ariaLabel || undefined}
    {disabled}
    onclick={toggleMenu}
    onkeydown={triggerKeydown}
  >
    <span class={["filter-select-value", selectedLabel ? "" : "is-placeholder"].filter(Boolean).join(" ")}>{selectedLabel || placeholder}</span>
    <span class="filter-select-chevron" aria-hidden="true">▾</span>
  </button>
  {#if open}
    <div class="filter-select-menu" bind:this={menuEl} style={menuStyle}>
      <div class="filter-select-search">
        <input
          id={filterId}
          bind:this={filterEl}
          class="filter-select-input"
          type="text"
          role="combobox"
          aria-expanded="true"
          aria-controls={listboxId}
          aria-activedescendant={activeId}
          aria-autocomplete="list"
          aria-label={ariaLabel ? `Filtrer ${ariaLabel}` : "Filtrer les options"}
          placeholder="Filtrer…"
          value={filter}
          oninput={handleFilterInput}
          onkeydown={menuKeydown}
          autocomplete="off"
        />
      </div>
      <div class="filter-select-list" id={listboxId} role="listbox" aria-label={ariaLabel || "Options"} tabindex="-1" onkeydown={menuKeydown}>
        {#if !filtered.length}
          <div class="filter-select-empty small muted" role="status">Aucun résultat</div>
        {:else}
          {#each filtered as option, index (option.value)}
            <button
              type="button"
              id={`${listboxId}-opt-${index}`}
              role="option"
              aria-selected={option.value === value}
              class={["filter-select-option", index === activeIndex ? "is-active" : "", option.value === value ? "is-selected" : ""].filter(Boolean).join(" ")}
              tabindex="-1"
              onmousedown={(event) => event.preventDefault()}
              onclick={() => selectOption(option)}
              onmouseenter={() => (activeIndex = index)}
            >
              <span class="filter-select-option-label">{option.label}</span>
              {#if option.value === value}<span class="filter-select-check" aria-hidden="true">✓</span>{/if}
            </button>
          {/each}
        {/if}
      </div>
    </div>
  {/if}
</div>
