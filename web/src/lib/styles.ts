// selectClass styles a native select. While "Select…" (the empty option) is chosen, its text is
// muted like a placeholder; the options in the open list keep the normal colour.
export const selectClass =
  "h-9 w-full min-w-0 rounded-md border border-input bg-card px-3 text-sm has-[option[value='']:checked]:text-muted-foreground [&_option]:text-foreground"
