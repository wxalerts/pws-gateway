import { useEffect, useState, type FormEvent } from 'react';
import { api, errorMessage, type HomeAssistantSettings, type HomeAssistantStatus } from '../api';
import { Alert } from '../components/Alert';
import { Badge } from '../components/Badge';
import { Button } from '../components/Button';
import { Card } from '../components/Card';
import { CheckboxField, TextField } from '../components/fields';
import { usePoll } from '../lib/usePoll';

const STATE: Record<
  HomeAssistantStatus['state'],
  { label: string; tone: 'ok' | 'info' | 'bad' | 'neutral' }
> = {
  off: { label: 'Off', tone: 'neutral' },
  connecting: { label: 'Connecting', tone: 'info' },
  connected: { label: 'Connected', tone: 'ok' },
  error: { label: 'Cannot connect', tone: 'bad' },
};

interface FormProps {
  settings: HomeAssistantSettings;
  passwordSet: boolean;
  onSave: (settings: HomeAssistantSettings, password: string) => Promise<void>;
}

/** The broker settings form. Exported on its own for tests. */
export function HomeAssistantForm({ settings, passwordSet, onSave }: FormProps) {
  const [enabled, setEnabled] = useState(settings.enabled);
  const [url, setUrl] = useState(settings.broker_url);
  const [username, setUsername] = useState(settings.username);
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [saved, setSaved] = useState(false);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    setSaved(false);
    try {
      let broker = url.trim();
      // A bare host is what most people type.
      if (broker && !broker.includes('://')) broker = `mqtt://${broker}`;
      if (broker && !/:\d+(\/|$)/.test(broker)) broker = `${broker}:1883`;
      await onSave({ enabled, broker_url: broker, username: username.trim() }, password);
      setUrl(broker);
      setPassword('');
      setSaved(true);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <form onSubmit={submit} className="form-narrow" aria-label="Home Assistant settings">
      <CheckboxField
        label="Send my stations to Home Assistant"
        checked={enabled}
        onChange={(e) => setEnabled(e.target.checked)}
        hint="Turning this off removes the sensors from Home Assistant."
      />
      <TextField
        label="MQTT broker"
        value={url}
        onChange={(e) => setUrl(e.target.value)}
        placeholder="homeassistant.local"
        hint="The broker your Home Assistant uses. The port is 1883 unless you give one."
      />
      <TextField
        label="Username"
        autoComplete="off"
        value={username}
        onChange={(e) => setUsername(e.target.value)}
      />
      <TextField
        label="Password"
        type="password"
        autoComplete="new-password"
        value={password}
        onChange={(e) => setPassword(e.target.value)}
        placeholder={passwordSet ? 'Stored, leave blank to keep it' : ''}
      />
      {error && (
        <Alert tone="bad" live>
          {error}
        </Alert>
      )}
      {saved && !error && (
        <Alert tone="ok" live>
          Saved.
        </Alert>
      )}
      <div className="btn-row">
        <Button type="submit" variant="primary" busy={busy}>
          Save
        </Button>
      </div>
    </form>
  );
}

export function HomeAssistantPage() {
  const config = usePoll((s) => api.config.get({ signal: s }), 30000);
  const status = usePoll((s) => api.homeassistant.get({ signal: s }), 5000);

  useEffect(() => {
    document.title = 'Home Assistant | PWS Gateway';
  }, []);

  const settings = config.data?.homeassistant as HomeAssistantSettings | undefined;
  const st = status.data;

  return (
    <>
      <div className="page-header">
        <h1>Home Assistant</h1>
        {st && <Badge tone={STATE[st.state].tone}>{STATE[st.state].label}</Badge>}
      </div>
      <div className="stack">
        <p className="muted">
          Your selected stations appear in Home Assistant over your own network, using MQTT
          discovery. This works without a WxAlerts account or an internet connection.
        </p>
        {config.error && !config.data && <Alert tone="bad">{errorMessage(config.error)}</Alert>}
        {st?.error && <Alert tone="bad">{st.error}</Alert>}
        {st?.state === 'connected' && (
          <Alert tone="ok">
            Publishing {st.sensors} sensors. Look for them under the MQTT integration.
          </Alert>
        )}
        {settings && (
          <Card title="Settings" id="ha">
            <HomeAssistantForm
              key={JSON.stringify(settings)}
              settings={settings}
              passwordSet={st?.password_set ?? false}
              onSave={async (next, password) => {
                if (password) await api.homeassistant.setPassword(password);
                await api.homeassistant.save(next);
                await Promise.all([config.refresh(), status.refresh()]);
              }}
            />
          </Card>
        )}
      </div>
    </>
  );
}
