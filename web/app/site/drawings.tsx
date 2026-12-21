import type { ReactNode } from "react";
import { Check, KeyRound } from "lucide-react";

import type { Texts } from "./texts";

/** The kipit apps' icons: their tile and what is on it (each repo's web/public/icon.svg). */
const small = "translate(4.6 12.9) scale(.55) translate(-5 -6.5)";
const icons: Record<string, { tile: string; mark: ReactNode }> = {
  kipitrek: { tile: "#1a2b22", mark: <path d="M5.5 20 9.5 13.5 13.5 20Z" fill="#ff6b4a" stroke="#ff6b4a" strokeLinejoin="round" /> },
  kipitfit: {
    tile: "#2a1a2e",
    mark: <path d="M4.2 15.9h1.4V14h2.2v2.85h4.4V14h2.2v1.9h1.4v3.2h-1.4V21h-2.2v-2.85H7.8V21H5.6v-1.9H4.2z" fill="#3dd6b0" />,
  },
  kipitchat: {
    tile: "#2e2114",
    mark: <path transform={small} d="M8 6.5h10a3 3 0 0 1 3 3v5a3 3 0 0 1-3 3h-6.5l-4 3.5v-3.6A3 3 0 0 1 5 14.5v-5a3 3 0 0 1 3-3Z" fill="#ff9f1c" />,
  },
  kipitspend: {
    tile: "#1c2410",
    mark: (
      <g fill="none" stroke="#a3e635" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round">
        <path d="M7.5 20.5v-6.5M5.3 16.2l2.2-2.2 2.2 2.2" />
        <path d="M12.5 14v6.5M10.3 18.3l2.2 2.2 2.2-2.2" stroke="#5f8a22" />
      </g>
    ),
  },
  kipitshare: {
    tile: "#0c2533",
    mark: (
      <path
        transform={small}
        d="M13 4v10M8.5 9.5 13 14l4.5-4.5M5 16v2.5A1.5 1.5 0 0 0 6.5 20h13a1.5 1.5 0 0 0 1.5-1.5V16"
        fill="none"
        stroke="#38bdf8"
        strokeWidth="2.4"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    ),
  },
};

function AppIcon({ app, className }: { app: string; className: string }) {
  return (
    <svg viewBox="1 1 24 24" className={`shrink-0 rounded-[21%] ring-white/15 dark-ring ${className}`}>
      <rect x="1" y="1" width="24" height="24" fill={icons[app].tile} />
      {icons[app].mark}
    </svg>
  );
}

/** Someone, as the logo draws them. */
function Person({ color, className }: { color: string; className: string }) {
  return (
    <svg viewBox="0 0 24 24" className={`shrink-0 ${className}`} fill={color}>
      <circle cx="12" cy="9.6" r="4.6" />
      <path d="M3.6 24a8.4 8.4 0 0 1 16.8 0Z" />
    </svg>
  );
}

const people = { Nora: "#ff4fa3", Sam: "#4f6bff", Elif: "#f5a118", Tomás: "#12a583" };

const Face = ({ name }: { name: keyof typeof people }) => (
  <span className="grid size-11 shrink-0 place-items-end overflow-hidden rounded-full bg-field">
    <Person color={people[name]} className="size-full" />
  </span>
);

/** A badge on its strap, and the apps it opens, one after the other. The strap comes from the top of the page beside
    the title, and from a rail when the title is above it. */
export function Badge({ t }: { t: Texts["hero"] }) {
  return (
    <figure role="img" aria-label={t.alt} className="relative grid items-center border-strap max-lg:-mx-4 max-lg:overflow-hidden max-lg:border-t-8 max-lg:px-4 max-lg:pt-20 max-lg:pb-10 max-sm:pb-0 sm:grid-cols-[15rem_1fr] sm:max-lg:-mx-8 sm:max-lg:px-8">
      <div className="badge relative z-10 mx-auto w-60 sm:mx-0">
        <div className="absolute bottom-full left-1/2 -mb-6 h-[60rem] w-7 -translate-x-1/2 bg-strap" />
        <div className="relative rounded-[1.75rem] bg-panel p-4 pt-5 text-ink shadow-[0_24px_50px_-18px_rgb(46_21_38/0.6)]">
          <div className="mx-auto h-2.5 w-14 rounded-full bg-strap" />
          <div className="mt-4 grid h-44 place-items-end justify-center overflow-hidden rounded-2xl bg-tile">
            <Person color="#ff4fa3" className="size-40" />
          </div>
          <div className="mt-4 font-display text-3xl font-bold tracking-tight">Nora</div>
          <div className="text-soft">nora@example.com</div>
          <div className="mt-4 flex items-center gap-2 border-t border-line pt-3 text-sm font-medium">
            <KeyRound className="size-4 shrink-0 text-accent" />
            {t.with}
          </div>
        </div>
      </div>
      <ul className="mx-auto -mt-3 w-full max-w-sm space-y-2 sm:mt-0 sm:-ml-6">
        {Object.keys(icons).map((app, i) => (
          <li
            key={app}
            style={{ "--n": i } as React.CSSProperties}
            className="opens flex items-center gap-3 rounded-2xl bg-panel py-2.5 pr-4 pl-3 text-ink first:pt-8 sm:pl-14 sm:first:pt-2.5"
          >
            <AppIcon app={app} className="size-9" />
            <span className="font-semibold">{app}</span>
            <span className="ml-auto flex items-center gap-1.5 text-sm whitespace-nowrap text-good">
              <Check className="size-4" strokeWidth={3} />
              <span className="lg:max-xl:hidden">{t.in}</span>
            </span>
          </li>
        ))}
      </ul>
    </figure>
  );
}

const panel = "rounded-3xl border border-line bg-panel p-5 sm:p-7";

export function Friends({ t }: { t: Texts["friends"] }) {
  return (
    <figure role="img" aria-label={t.alt} className={panel}>
      <div className="font-display text-2xl font-bold tracking-tight">{t.heading}</div>
      <ul className="mt-4 divide-y divide-line">
        {(["Sam", "Elif"] as const).map((name) => (
          <li key={name} className="flex items-center gap-3 py-3.5">
            <Face name={name} />
            <span className="font-semibold">{name}</span>
            <span className="ml-auto flex gap-1.5">
              {["kipitrek", "kipitfit", "kipitchat"].map((app) => (
                <AppIcon key={app} app={app} className="size-8" />
              ))}
            </span>
          </li>
        ))}
        <li className="flex items-center gap-3 pt-3.5">
          <Face name="Tomás" />
          <span className="min-w-0">
            <span className="block font-semibold">Tomás</span>
            <span className="block text-sm text-soft">{t.asks}</span>
          </span>
          <span className="ml-auto rounded-full bg-accent px-4 py-2 text-sm font-semibold text-accent-ink">{t.accept}</span>
        </li>
      </ul>
    </figure>
  );
}

export function Consent({ t }: { t: Texts["apps"] }) {
  return (
    <figure role="img" aria-label={t.alt} className={`${panel} mx-auto max-w-md`}>
      <div className="font-display text-2xl font-bold tracking-tight">{t.ask}</div>
      <p className="mt-1 text-soft">{t.back}</p>
      <ul className="mt-5 space-y-3 border-y border-line py-5">
        {t.knows.map((what) => (
          <li key={what} className="flex gap-3">
            <span className="mt-2 size-2 shrink-0 rounded-full bg-accent" />
            {what}
          </li>
        ))}
      </ul>
      <div className="mt-5 space-y-2 text-center font-semibold">
        <div className="rounded-xl bg-accent py-3 text-accent-ink">{t.allow}</div>
        <div className="rounded-xl border border-line py-3">{t.deny}</div>
      </div>
    </figure>
  );
}

export function Log({ t }: { t: Texts["safe"] }) {
  return (
    <figure role="img" aria-label={t.alt} className={panel}>
      <div className="font-display text-2xl font-bold tracking-tight">{t.heading}</div>
      <ol className="mt-4 divide-y divide-line">
        {t.events.map(({ time, who, what, bad }) => (
          <li key={time} className="grid grid-cols-[3.25rem_1fr] items-baseline gap-x-2 py-3">
            <span className="text-sm text-soft tabular-nums">{time}</span>
            <span>
              <span className={`block font-medium ${bad ? "text-bad" : ""}`}>{what}</span>
              <span className="text-sm text-soft">{who}</span>
            </span>
          </li>
        ))}
      </ol>
    </figure>
  );
}
