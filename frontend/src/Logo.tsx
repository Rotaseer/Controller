// The Rotaseer mark: an open ring with one arrowhead around a solid core.
// Same geometry as docs/brand/logo-mark.svg.
type LogoMarkProps = {
  size?: number;
  title?: string;
};

export function LogoMark({ size = 28, title }: LogoMarkProps) {
  const labelled = Boolean(title);
  return (
    <svg
      className="logo-mark"
      viewBox="0 0 32 32"
      width={size}
      height={size}
      role={labelled ? "img" : undefined}
      aria-hidden={labelled ? undefined : true}
      focusable="false"
    >
      {labelled && <title>{title}</title>}
      <path d="M23.66 9.57A10 10 0 1 1 12.58 6.60" fill="none" stroke="var(--verdigris, #17756f)" strokeWidth="4" />
      <path d="M11.28 3.03L17.70 6.15L13.88 10.17Z" fill="var(--verdigris, #17756f)" />
      <circle cx="16" cy="16" r="4.5" fill="var(--ink, #17211f)" />
    </svg>
  );
}
