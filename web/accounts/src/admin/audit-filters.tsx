import { useQuery } from "@tanstack/react-query";
import { cn } from "cn";
import { ChevronsUpDown, ListFilter, Search, TriangleAlert, X } from "lucide-react";
import { useEffect, useState } from "react";
import { Button } from "@kipit-labs/kipitidy/button";
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@kipit-labs/kipitidy/command";
import { Input } from "@kipit-labs/kipitidy/input";
import { InputGroup, InputGroupAddon, InputGroupInput } from "@kipit-labs/kipitidy/input-group";
import { Popover, PopoverContent, PopoverTrigger } from "@kipit-labs/kipitidy/popover";
import { Sheet, SheetClose, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle, SheetTrigger } from "@kipit-labs/kipitidy/sheet";
import { Toggle } from "@kipit-labs/kipitidy/toggle";

import { accountsKeys, useApi } from "../state.js";
import { useT } from "../t.js";
import type { AuditKind } from "../types.gen.js";
import { auditCategories, categoryDot, categoryLabel, useAuditKinds } from "./audit-kinds.js";
import { countFilters, isAlarmingOnly, noFilters, type AuditFilters } from "./audit.js";

type Props = { filters: AuditFilters; set: (f: AuditFilters) => void };

/** The filters above the log on a desktop: each control in a row, and a chip for the account's admin. */
export function AuditFilterBar({ filters, set }: Props) {
  const { t } = useT();
  const { alarming } = useAuditKinds();
  return (
    <div className="space-y-2">
      <div role="group" aria-label={t("audit.filters")} className="flex flex-wrap items-center gap-2">
        <SearchInput filters={filters} set={set} className="min-w-64 flex-[1_1_18rem]" />
        <KindPicker filters={filters} set={set} />
        <AlarmingToggle filters={filters} set={set} />
        <AccountPicker filters={filters} set={set} className="max-w-64" />
        <IPInput filters={filters} set={set} className="w-40" />
        <Dates filters={filters} set={set} />
        {countFilters(filters, alarming) > 0 && (
          <Button variant="ghost" onClick={() => set(noFilters)}>
            {t("audit.clear")}
          </Button>
        )}
      </div>
      {filters.actor && <Chips filters={{ ...noFilters, actor: filters.actor }} set={(f) => set({ ...filters, actor: f.actor })} />}
    </div>
  );
}

/** The filters on a phone: search, and a button opening the others in a sheet; chips say which are on. */
export function AuditFilterSheet({ filters, set }: Props) {
  const { t } = useT();
  const { alarming } = useAuditKinds();
  const n = countFilters({ ...filters, q: "" }, alarming);
  return (
    <div className="space-y-2">
      <div className="flex gap-2">
        <SearchInput filters={filters} set={set} className="flex-1" />
        <Sheet>
          <SheetTrigger asChild>
            <Button variant="outline">
              <ListFilter />
              {n ? t("audit.filtersCount", { count: n }) : t("audit.filters")}
            </Button>
          </SheetTrigger>
          <SheetContent side="bottom" className="max-h-[85svh] overflow-y-auto pb-[env(safe-area-inset-bottom)]">
            <SheetHeader>
              <SheetTitle>{t("audit.filters")}</SheetTitle>
              <SheetDescription>{t("audit.filtersDescription")}</SheetDescription>
            </SheetHeader>
            <div className="grid gap-3 px-4">
              <div className="flex gap-2">
                <KindPicker filters={filters} set={set} className="flex-1" />
                <AlarmingToggle filters={filters} set={set} />
              </div>
              <AccountPicker filters={filters} set={set} className="w-full" />
              <IPInput filters={filters} set={set} />
              <Dates filters={filters} set={set} stacked />
            </div>
            <SheetFooter className="flex-row">
              <Button variant="outline" className="flex-1" disabled={!countFilters(filters, alarming)} onClick={() => set(noFilters)}>
                {t("audit.clear")}
              </Button>
              <SheetClose asChild>
                <Button className="flex-1">{t("audit.done")}</Button>
              </SheetClose>
            </SheetFooter>
          </SheetContent>
        </Sheet>
      </div>
      <Chips filters={{ ...filters, q: "" }} set={(f) => set({ ...f, q: filters.q })} />
    </div>
  );
}

/** The search, sent once typing pauses. */
function SearchInput({ filters, set, className }: Props & { className?: string }) {
  const { t } = useT();
  const [text, setText] = useState(filters.q);
  // Cleared or set from elsewhere (a link, Clear): show it, unless it is what was typed.
  const [shown, setShown] = useState(filters.q);
  if (shown !== filters.q) {
    setShown(filters.q);
    if (text.trim() !== filters.q) setText(filters.q);
  }
  useEffect(() => {
    if (text.trim() === filters.q) return;
    const timer = setTimeout(() => set({ ...filters, q: text.trim() }), 300);
    return () => clearTimeout(timer);
  }, [text, filters, set]);
  return (
    <InputGroup className={className}>
      <InputGroupAddon>
        <Search />
      </InputGroupAddon>
      <InputGroupInput type="search" className="text-ellipsis" aria-label={t("audit.search")} placeholder={t("audit.searchPlaceholder")} maxLength={100} value={text} onChange={(e) => setText(e.target.value)} />
    </InputGroup>
  );
}

/** Pick the kinds of event, by category. */
function KindPicker({ filters, set, className }: Props & { className?: string }) {
  const { t } = useT();
  const { kinds, info } = useAuditKinds();
  const toggle = (k: AuditKind) => set({ ...filters, kind: filters.kind.includes(k) ? filters.kind.filter((x) => x !== k) : [...filters.kind, k] });
  const n = filters.kind.length;
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="outline" className={cn("justify-between", className)}>
          {n === 1 ? info(filters.kind[0]).label : n ? t("audit.eventsCount", { count: n }) : t("audit.events")}
          <ChevronsUpDown className="opacity-50" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-80 p-0">
        <Command>
          <CommandInput placeholder={t("audit.findEvent")} />
          <CommandList className="max-h-80">
            <CommandEmpty>{t("audit.noEvent")}</CommandEmpty>
            {auditCategories.map((c) => {
              const inCategory = kinds.filter((k) => k.category === c);
              if (!inCategory.length) return null;
              const heading = categoryLabel(c, t);
              return (
                <CommandGroup
                  key={c}
                  heading={
                    <span className="flex items-center gap-2">
                      <span aria-hidden className={cn("size-2 rounded-full", categoryDot[c])} />
                      {heading}
                    </span>
                  }
                >
                  {inCategory.map(({ kind, label }) => (
                    <CommandItem key={kind} value={kind} keywords={[label, heading]} data-checked={filters.kind.includes(kind)} onSelect={() => toggle(kind)}>
                      {label}
                    </CommandItem>
                  ))}
                </CommandGroup>
              );
            })}
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}

function AlarmingToggle({ filters, set }: Props) {
  const { t } = useT();
  const { alarming } = useAuditKinds();
  return (
    <Toggle
      variant="outline"
      size="lg"
      pressed={isAlarmingOnly(filters.kind, alarming)}
      onPressedChange={(on) => set({ ...filters, kind: on ? [...alarming] : [] })}
      className="aria-pressed:border-destructive/40 aria-pressed:bg-destructive/10 aria-pressed:text-destructive"
    >
      <TriangleAlert />
      {t("audit.alarmingOnly")}
    </Toggle>
  );
}

/** Pick the account: one of the users, or any email typed (a failed sign-in's, a deleted account's). */
function AccountPicker({ filters, set, className }: Props & { className?: string }) {
  const { t } = useT();
  const api = useApi();
  const [open, setOpen] = useState(false);
  const [search, setSearch] = useState("");
  const users = useQuery({ queryKey: accountsKeys.users, queryFn: () => api.users(), enabled: open });
  const pick = (email: string) => {
    set({ ...filters, email });
    setOpen(false);
    setSearch("");
  };
  const typed = search.trim();
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button variant="outline" className={cn("justify-between", className)}>
          <span className={cn("truncate", !filters.email && "text-muted-foreground")}>
            <span className="sr-only">{t("audit.account")}: </span>
            {filters.email || t("audit.anyAccount")}
          </span>
          <ChevronsUpDown className="opacity-50" />
        </Button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-80 p-0">
        <Command>
          <CommandInput placeholder={t("audit.findAccount")} value={search} onValueChange={setSearch} />
          <CommandList>
            {!typed && <CommandEmpty>{t("audit.noAccount")}</CommandEmpty>}
            {typed && !users.data?.some((u) => u.email === typed.toLowerCase()) && (
              <CommandGroup forceMount>
                <CommandItem forceMount value={`typed ${typed}`} onSelect={() => pick(typed)}>
                  {t("audit.useEmail", { email: typed })}
                </CommandItem>
              </CommandGroup>
            )}
            {filters.email && (
              <CommandItem value="any account" onSelect={() => pick("")}>
                {t("audit.anyAccount")}
              </CommandItem>
            )}
            <CommandGroup heading={t("admin.users")}>
              {users.data?.map((u) => (
                <CommandItem key={u.id} value={u.email} keywords={[u.name]} data-checked={u.email === filters.email} onSelect={() => pick(u.email)}>
                  <span className="min-w-0">
                    {u.name && <span className="block truncate">{u.name}</span>}
                    <span className="block truncate text-xs text-muted-foreground">{u.email}</span>
                  </span>
                </CommandItem>
              ))}
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}

/** The IP, applied on Enter or leaving the field: one half typed would be refused. */
function IPInput({ filters, set, className }: Props & { className?: string }) {
  const { t } = useT();
  const [text, setText] = useState(filters.ip);
  const [shown, setShown] = useState(filters.ip);
  if (shown !== filters.ip) {
    setShown(filters.ip);
    setText(filters.ip);
  }
  const apply = () => text.trim() !== filters.ip && set({ ...filters, ip: text.trim() });
  return (
    <Input
      aria-label={t("audit.ip")}
      placeholder={t("audit.ip")}
      inputMode="text"
      autoCapitalize="off"
      spellCheck={false}
      value={text}
      onChange={(e) => setText(e.target.value)}
      onBlur={apply}
      onKeyDown={(e) => e.key === "Enter" && apply()}
      className={cn("font-mono placeholder:font-sans", className)}
    />
  );
}

function Dates({ filters, set, stacked }: Props & { stacked?: boolean }) {
  const { t } = useT();
  return (
    <div className={cn("gap-2", stacked ? "grid grid-cols-2" : "flex items-center")}>
      {(["from", "to"] as const).map((k) => (
        <label key={k} className={cn("flex min-w-0 gap-2 text-sm text-muted-foreground", stacked ? "flex-col" : "items-center")}>
          {k === "from" ? t("audit.from") : t("audit.to")}
          <Input
            type="date"
            value={filters[k]}
            min={k === "to" ? filters.from || undefined : undefined}
            max={k === "from" ? filters.to || undefined : undefined}
            onChange={(e) => set({ ...filters, [k]: e.target.value })}
            className={cn("min-w-0 text-foreground", !stacked && "w-auto")}
          />
        </label>
      ))}
    </div>
  );
}

/** Each filter on, with a button taking it off. */
function Chips({ filters, set }: Props) {
  const { t } = useT();
  const { alarming, info } = useAuditKinds();
  const chips: { label: string; off: AuditFilters }[] = [];
  if (isAlarmingOnly(filters.kind, alarming)) chips.push({ label: t("audit.alarmingOnly"), off: { ...filters, kind: [] } });
  else for (const k of filters.kind) chips.push({ label: info(k).label, off: { ...filters, kind: filters.kind.filter((x) => x !== k) } });
  if (filters.email) chips.push({ label: filters.email, off: { ...filters, email: "" } });
  if (filters.actor) chips.push({ label: t("audit.byActor", { actor: filters.actor }), off: { ...filters, actor: "" } });
  if (filters.ip) chips.push({ label: filters.ip, off: { ...filters, ip: "" } });
  if (filters.from) chips.push({ label: `${t("audit.from")} ${filters.from}`, off: { ...filters, from: "" } });
  if (filters.to) chips.push({ label: `${t("audit.to")} ${filters.to}`, off: { ...filters, to: "" } });
  if (!chips.length) return null;
  return (
    <ul aria-label={t("audit.activeFilters")} className="flex flex-wrap gap-1.5">
      {chips.map((c) => (
        <li key={c.label}>
          <button
            type="button"
            onClick={() => set(c.off)}
            aria-label={t("audit.removeFilter", { filter: c.label })}
            className="inline-flex max-w-64 items-center gap-1 rounded-full bg-muted py-1 pr-1.5 pl-2.5 text-xs font-medium hover:bg-muted/70"
          >
            <span className="truncate">{c.label}</span>
            <X className="size-3.5 shrink-0 opacity-60" />
          </button>
        </li>
      ))}
    </ul>
  );
}
