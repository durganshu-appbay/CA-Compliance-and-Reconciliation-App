import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ErrorState, LoadingRows } from '@/components/States'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { FieldErrors, type LlmSettings, type LlmSettingsInput, api } from '@/lib/api'
import { formatDate } from '@/lib/dates'

const inUseText: Record<LlmSettings['inUse'], string> = {
  saved: 'These settings are in use.',
  server: "Nothing is saved, so the server's own model settings are in use.",
  off: 'The AI model is off: suggestions are not offered, and everything else works as usual.',
}

// AiModelPage is Settings, AI model (admin only; the server enforces it): which OpenAI-compatible
// model server the app's suggestions use. The API key is sent in only; the page shows just that
// one is saved and its last four characters.
export function AiModelPage() {
  const settings = useQuery({ queryKey: ['llm-settings'], queryFn: api.llmSettings })
  if (settings.isPending) return <div className="p-6"><LoadingRows label="Loading the AI model settings" /></div>
  if (settings.isError) return <div className="p-6"><ErrorState message={settings.error.message} onRetry={() => settings.refetch()} /></div>
  return <SettingsForm key={settings.data.updatedAt} saved={settings.data} />
}

function SettingsForm({ saved }: { saved: LlmSettings }) {
  const queryClient = useQueryClient()
  const [form, setForm] = useState({ provider: saved.provider, url: saved.url, model: saved.model, enabled: saved.enabled })
  const [key, setKey] = useState('')
  const [removeKey, setRemoveKey] = useState(false)
  const [errors, setErrors] = useState<Record<string, string>>({})
  const save = useMutation({
    mutationFn: (s: LlmSettingsInput) => api.saveLlmSettings(s),
    onSuccess: (v) => {
      setErrors({})
      setKey('')
      setRemoveKey(false)
      queryClient.setQueryData(['llm-settings'], v)
    },
    onError: (e) => setErrors(e instanceof FieldErrors ? e.errors : { form: e.message }),
  })
  const test = useMutation({ mutationFn: api.testLlmSettings })
  const urlChanged = saved.keySaved && form.url.trim().replace(/\/+$/, '') !== saved.url
  const submit = () => {
    const input: LlmSettingsInput = { ...form }
    if (key.trim() !== '') input.key = key
    else if (removeKey) input.key = ''
    save.mutate(input)
  }
  const field = (id: keyof typeof form, label: string, hint?: string) => (
    <div className="grid gap-1.5">
      <Label htmlFor={`ai-${id}`}>{label}</Label>
      <Input
        id={`ai-${id}`}
        value={form[id] as string}
        aria-invalid={errors[id] ? true : undefined}
        onChange={(e) => setForm({ ...form, [id]: e.target.value })}
      />
      {hint && <span className="text-[12px] text-muted-foreground">{hint}</span>}
      {errors[id] && <span className="text-[13px] text-destructive">{errors[id]}</span>}
    </div>
  )
  return (
    <div className="grid max-w-2xl gap-4 p-6">
      <div>
        <h1 className="text-[19px] font-semibold">AI model</h1>
        <p className="mt-1 text-[13px] text-muted-foreground">
          The model only suggests (for example a ledger's category); people decide, and the app does every calculation
          itself. Any OpenAI-compatible model server works.
        </p>
      </div>
      <div role="note" className="rounded-md border border-caution-line bg-caution-soft px-3 py-2 text-[13px]">
        Names, PAN, GSTIN, amounts and other numbers are always removed from the text before it is sent, for every
        provider; this cannot be turned off. Some free or public services may keep or use the text sent to them: check the
        provider's terms before turning it on.
      </div>
      <p data-testid="ai-in-use">{inUseText[saved.inUse]}</p>
      <form className="grid gap-3" onSubmit={(e) => { e.preventDefault(); submit() }} aria-label="AI model settings">
        {field('provider', 'Provider', 'A name for your records, such as "Office vLLM"')}
        {field('url', 'Address', saved.offline ? 'https://… (http:// only for localhost)' : 'https://… (a public address)')}
        {field('model', 'Model', 'The model name the server serves')}
        <div className="grid gap-1.5">
          <Label htmlFor="ai-key">API key</Label>
          <Input
            id="ai-key"
            type="password"
            autoComplete="off"
            value={key}
            aria-invalid={errors.key ? true : undefined}
            onChange={(e) => setKey(e.target.value)}
            placeholder={saved.keySaved && !urlChanged ? 'Leave empty to keep the saved key' : ''}
          />
          {saved.keySaved && (
            <span className="text-[13px]" data-testid="ai-key-saved">
              Key saved (ends {saved.keyLast4}).{' '}
              <label className="inline-flex items-center gap-1">
                <input type="checkbox" checked={removeKey} onChange={(e) => setRemoveKey(e.target.checked)} /> Remove it
              </label>
            </span>
          )}
          {urlChanged && <span className="text-[13px] text-muted-foreground">The address changed: enter the key again, or remove it.</span>}
          {!saved.canSaveKey && (
            <span className="text-[13px] text-muted-foreground">
              A key cannot be saved: the server has no master key (CA_SECRET_KEY). A model without a key can still be used.
            </span>
          )}
          {errors.key && <span className="text-[13px] text-destructive">{errors.key}</span>}
        </div>
        <label className="flex items-center gap-2">
          <input type="checkbox" checked={form.enabled} onChange={(e) => setForm({ ...form, enabled: e.target.checked })} />
          Use this model for suggestions
        </label>
        {errors.form && <p role="alert" className="text-destructive">{errors.form}</p>}
        <div className="flex flex-wrap items-center gap-2">
          <Button type="submit" disabled={save.isPending}>Save</Button>
          <Button type="button" variant="outline" disabled={test.isPending} onClick={() => test.mutate()}>
            Test connection
          </Button>
          <span className="text-[12px] text-muted-foreground">The test sends one invented sentence with the saved settings.</span>
        </div>
        {test.data && (
          <p role="status" className={test.data.ok ? '' : 'text-destructive'}>{test.data.message}</p>
        )}
        {test.isError && <p role="alert" className="text-destructive">{test.error.message}</p>}
        {saved.updatedBy && (
          <p className="text-[12px] text-muted-foreground">
            Last changed by {saved.updatedBy} on {formatDate(saved.updatedAt.slice(0, 10))}.
          </p>
        )}
      </form>
    </div>
  )
}
