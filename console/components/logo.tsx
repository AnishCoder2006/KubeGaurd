// The KubeGuard mark: a hexagon (Kubernetes' shape) holding a gate bar.
export function Logo({ className = "h-7 w-7" }: { className?: string }) {
  return (
    <svg viewBox="0 0 32 32" className={className} aria-hidden fill="none">
      <path d="M16 2.5 27.7 9.25v13.5L16 29.5 4.3 22.75V9.25L16 2.5Z" stroke="currentColor" strokeWidth="2" strokeLinejoin="round" />
      <path d="M10.5 13h11M10.5 19h11" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
      <path d="M16 13v6" className="stroke-accent" strokeWidth="2.5" strokeLinecap="round" />
    </svg>
  );
}
