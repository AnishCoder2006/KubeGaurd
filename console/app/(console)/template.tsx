// A template (unlike the layout) mounts again on every navigation, so each page's blocks rise in
// one after another (.stagger in globals.css; still under reduced motion).
export default function ConsoleTemplate({ children }: { children: React.ReactNode }) {
  return <div className="stagger">{children}</div>;
}
