import type { ReactNode } from "react";

// The signed-out pages (sign-in, register, and setting a new password after
// a reset): a dark hero on the left with what the platform is, the form on
// a light panel on the right. Stacks on narrow screens. Layout and palette
// follow the Innovation Team's InnoStorm sign-in.
export function AuthShell({ children }: { children: ReactNode }) {
  return (
    <div className="auth">
      <section className="auth-hero" aria-label="About the platform">
        <div className="grid-lines" aria-hidden="true" />
        <div className="auth-hero-brand">
          <span className="auth-mark" aria-hidden="true">
            STI
          </span>
          <span className="auth-brand-name">Company Deployment Platform</span>
        </div>
        <div>
          <p className="auth-eyebrow">STI · Innovation Team</p>
          <h2 className="auth-title">
            Build with Claude Code.
            <br />
            Deploy in one step.
            <br />
            <em>Run on our own server.</em>
          </h2>
          <p className="auth-tagline">
            Apps employees build with Claude Code are checked, scanned and approved, then served on the company
            network. No cloud, no tickets.
          </p>
          <div className="auth-pillars">
            <div className="auth-pillar">
              <PillarIcon d="M4 17l6-6-6-6M12 19h8" />
              <strong>From Claude Code</strong>
              <span>One request deploys it</span>
            </div>
            <div className="auth-pillar">
              <PillarIcon d="M9 12l2 2 4-4M12 3l7 3v6c0 4.5-3 7.5-7 9-4-1.5-7-4.5-7-9V6z" />
              <strong>Signed approval</strong>
              <span>Production needs a key</span>
            </div>
            <div className="auth-pillar">
              <PillarIcon d="M3 12h18M12 3a15 15 0 0 1 0 18M12 3a15 15 0 0 0 0 18M12 3a9 9 0 1 1 0 18 9 9 0 0 1 0-18" />
              <strong>Company LAN</strong>
              <span>Data stays inside</span>
            </div>
          </div>
        </div>
        <p className="auth-foot">Internal use only · company network</p>
      </section>
      <section className="auth-panel">
        <div className="auth-card">{children}</div>
      </section>
    </div>
  );
}

function PillarIcon({ d }: { d: string }) {
  return (
    <svg aria-hidden="true" viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
      <path d={d} />
    </svg>
  );
}
