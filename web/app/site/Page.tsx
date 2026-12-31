import type { ReactNode } from "react";

import { Badge, Consent, Friends, Log } from "./drawings";
import { FlagFR, FlagGB } from "./flags";
import { texts, type Lang, type Texts } from "./texts";

const repo = "https://github.com/kipit-labs/kipitid";
const languages = [
  { value: "en", name: "English", href: import.meta.env.BASE_URL, Flag: FlagGB },
  { value: "fr", name: "Français", href: `${import.meta.env.BASE_URL}fr/`, Flag: FlagFR },
] as const;

const wide = "mx-auto max-w-7xl px-4 sm:px-8";
const heading = "font-display text-[clamp(2rem,4vw,3.25rem)] leading-[1.02] font-bold tracking-[-0.03em] text-balance";
const button = "rounded-full bg-cta font-semibold whitespace-nowrap text-cta-ink hover:opacity-90";

const Mark = ({ className }: { className: string }) => (
  <img src={`${import.meta.env.BASE_URL}logo.svg`} alt="" className={`dark-ring ring-white/20 ${className}`} />
);

function Header({ t, lang }: { t: Texts; lang: Lang }) {
  return (
    <header className={`${wide} relative z-20 flex items-center justify-between gap-2 py-4`}>
      <a href={languages.find((l) => l.value === lang)!.href} className="flex items-center gap-2 rounded-md font-display text-lg font-bold tracking-tight">
        <Mark className="size-7 rounded-md" />
        kipitid
      </a>
      <nav className="flex items-center gap-1 text-sm font-semibold" aria-label={t.nav}>
        {languages.map(({ value, name, href, Flag }) => (
          <a
            key={value}
            href={href}
            hrefLang={value}
            lang={value}
            aria-label={name}
            title={name}
            aria-current={value === lang ? "true" : undefined}
            className="grid h-10 w-9 place-items-center rounded-full hover:bg-current/10 aria-[current]:bg-current/15"
          >
            <Flag className="h-3 w-4.5 rounded-[2px]" />
          </a>
        ))}
        <a href={`${repo}#quick-start`} className="ml-1 rounded-full px-3 py-2.5 whitespace-nowrap hover:bg-current/10">
          {t.start}
        </a>
        <a href={demo(lang)} className={`${button} px-4 py-2.5 max-sm:hidden`}>
          {t.demo}
        </a>
      </nav>
    </header>
  );
}

const demo = (lang: Lang) => `${import.meta.env.BASE_URL}demo/?lang=${lang}`;

const Actions = ({ t, lang }: { t: Texts; lang: Lang }) => (
  <div className="mt-8 flex flex-wrap items-center gap-2">
    <a href={demo(lang)} className={`${button} px-6 py-3`}>
      {t.demo}
    </a>
    <a href={`${repo}#quick-start`} className="rounded-full px-5 py-3 font-semibold hover:bg-current/10">
      {t.start}
    </a>
  </div>
);

function Section({ title, texts: paragraphs, flip, children }: { title: string; texts: string[]; flip?: boolean; children: ReactNode }) {
  return (
    <section className={`${wide} grid items-center gap-10 py-14 lg:grid-cols-12 lg:gap-12 lg:py-20`}>
      <div className={flip ? "lg:order-2 lg:col-span-5 lg:col-start-8" : "lg:col-span-5"}>
        <h2 className={heading}>{title}</h2>
        <div className="mt-5 max-w-[36rem] space-y-4 text-lg leading-relaxed text-pretty text-soft">
          {paragraphs.map((p) => (
            <p key={p}>{p}</p>
          ))}
        </div>
      </div>
      <div className={flip ? "min-w-0 lg:order-1 lg:col-span-6" : "min-w-0 lg:col-span-6 lg:col-start-7"}>{children}</div>
    </section>
  );
}

export function Page({ lang }: { lang: Lang }) {
  const t: Texts = texts[lang];
  return (
    <>
      <div className="overflow-hidden bg-band text-band-ink [--focus:var(--band-ink)]">
        <Header t={t} lang={lang} />
        <section className={`${wide} grid gap-14 pt-10 pb-14 lg:grid-cols-12 lg:items-center lg:gap-8 lg:pt-12 lg:pb-20`}>
          <div className="relative z-20 lg:col-span-6">
            <h1 className="max-w-[12ch] font-display text-[clamp(2.9rem,6.6vw,6rem)] leading-[0.94] font-bold tracking-[-0.04em] text-balance">{t.hero.title}</h1>
            <p className="mt-6 max-w-[32rem] text-lg leading-relaxed text-pretty">{t.hero.text}</p>
            <Actions t={t} lang={lang} />
          </div>
          <div className="lg:col-span-6">
            <Badge t={t.hero} />
          </div>
        </section>
      </div>
      <main className="pt-6">
        <Section title={t.friends.title} texts={[t.friends.text, t.friends.profile]}>
          <Friends t={t.friends} />
        </Section>
        <Section title={t.apps.title} texts={[t.apps.text, t.apps.groups]} flip>
          <Consent t={t.apps} />
        </Section>
        <Section title={t.safe.title} texts={[t.safe.text, t.safe.log]}>
          <Log t={t.safe} />
        </Section>
        <section className={`${wide} py-14 lg:py-20`}>
          <h2 className={heading}>{t.details.title}</h2>
          <dl className="mt-10 grid gap-x-10 gap-y-9 sm:grid-cols-2 lg:grid-cols-3">
            {t.details.list.map(([term, text]) => (
              <div key={term} className="border-t-2 border-accent pt-4">
                <dt className="font-display text-xl font-bold tracking-tight">{term}</dt>
                <dd className="mt-2 leading-relaxed text-pretty text-soft">{text}</dd>
              </div>
            ))}
          </dl>
        </section>
        <section className="mt-10 bg-band text-band-ink [--focus:var(--band-ink)]">
          <div className={`${wide} py-20 lg:py-28`}>
            <h2 className="max-w-[14ch] font-display text-[clamp(2.5rem,6vw,5rem)] leading-[0.95] font-bold tracking-[-0.035em] text-balance">{t.closing.title}</h2>
            <p className="mt-5 max-w-[32rem] text-lg leading-relaxed">{t.closing.text}</p>
            <Actions t={t} lang={lang} />
          </div>
        </section>
      </main>
      <footer className={`${wide} flex flex-wrap items-center justify-between gap-4 py-8 text-sm text-soft`}>
        <span className="flex items-center gap-2">
          <Mark className="size-5 rounded" />
          kipitid
        </span>
        <a href={repo} className="rounded underline-offset-4 hover:text-ink hover:underline">
          {t.sourceOnGitHub}
        </a>
      </footer>
    </>
  );
}
