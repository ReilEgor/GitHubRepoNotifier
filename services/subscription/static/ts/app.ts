// The behaviour of the page (docs/spec/web.md). Every text from the API reaches the page through textContent, never
// innerHTML, so a repository name or an error message cannot inject markup.
import { listSubscriptions, subscribe, type ApiResult, type SubscriptionResponse } from './api.js';

/** The key lives only as long as the tab: sessionStorage is not shared with other tabs and is gone when it closes. */
const keyStorage = 'reponotifier.apiKey';

const text = {
  keySaved: 'Ключ збережено для цієї вкладки.',
  keyMissing: 'Введіть ключ API, щоб підписатися чи переглянути підписки.',
  subscribed: 'Підписку створено. Підтвердіть пошту за посиланням із листа.',
  noSubscriptions: 'Підписок немає.',
  invalidKey: 'Невірний ключ API.',
  repoNotFound: 'Репозиторій не знайдено на GitHub.',
  noReleases: 'У репозиторію ще немає релізів.',
  tooManyRequests: 'Забагато запитів, спробуйте за кілька секунд.',
  githubUnavailable: 'GitHub зараз недоступний, спробуйте пізніше.',
  failed: 'Не вдалося виконати запит.',
  confirmedYes: 'так',
  confirmedNo: 'ні',
  noTag: '—',
} as const;

function element<T extends HTMLElement>(id: string, type: { new (): T }): T {
  const found = document.getElementById(id);
  if (!(found instanceof type)) {
    throw new Error(`the page has no #${id}`);
  }
  return found;
}

const keyForm = element('key-form', HTMLFormElement);
const keyInput = element('key-input', HTMLInputElement);
const keyForget = element('key-forget', HTMLButtonElement);
const keyStatus = element('key-status', HTMLParagraphElement);

const subscribeFieldset = element('subscribe-fields', HTMLFieldSetElement);
const subscribeForm = element('subscribe-form', HTMLFormElement);
const subscribeEmail = element('subscribe-email', HTMLInputElement);
const subscribeRepository = element('subscribe-repository', HTMLInputElement);
const subscribeEmailError = element('subscribe-email-error', HTMLParagraphElement);
const subscribeRepositoryError = element('subscribe-repository-error', HTMLParagraphElement);
const subscribeStatus = element('subscribe-status', HTMLParagraphElement);

const listFieldset = element('list-fields', HTMLFieldSetElement);
const listForm = element('list-form', HTMLFormElement);
const listEmail = element('list-email', HTMLInputElement);
const listEmailError = element('list-email-error', HTMLParagraphElement);
const listStatus = element('list-status', HTMLParagraphElement);
const listTable = element('list-table', HTMLTableElement);
const listBody = element('list-body', HTMLTableSectionElement);

function storedKey(): string {
  return sessionStorage.getItem(keyStorage) ?? '';
}

/** Shows whether a key is set and enables the forms only when it is. */
function renderKey(): void {
  const key = storedKey();
  subscribeFieldset.disabled = key === '';
  listFieldset.disabled = key === '';
  keyForget.hidden = key === '';
  keyStatus.textContent = key === '' ? text.keyMissing : text.keySaved;
}

function forgetKey(): void {
  sessionStorage.removeItem(keyStorage);
  keyInput.value = '';
  renderKey();
}

type Tone = 'ok' | 'error';

function show(target: HTMLElement, message: string, tone: Tone): void {
  target.textContent = message;
  target.dataset['tone'] = tone;
}

function clear(...targets: HTMLElement[]): void {
  for (const t of targets) {
    t.textContent = '';
    delete t.dataset['tone'];
  }
}

/** The message for a failed call; a 401 also forgets the key, which is no longer worth keeping. */
function failureText(result: Exclude<ApiResult<unknown>, { kind: 'ok' }>): string {
  if (result.kind === 'network') {
    return text.failed;
  }
  switch (result.status) {
    case 400:
      return result.body.error ?? text.failed;
    case 401:
      forgetKey();
      return text.invalidKey;
    case 404:
      return text.repoNotFound;
    case 422:
      return text.noReleases;
    case 429:
      return text.tooManyRequests;
    case 503:
      return text.githubUnavailable;
    default:
      return result.requestId === null ? text.failed : `${text.failed} X-Request-ID: ${result.requestId}`;
  }
}

/** Puts every validation error under the field it is about; the rest go above the form. */
function showValidationErrors(errors: string[], fields: Record<string, HTMLElement>, status: HTMLElement): void {
  const general: string[] = [];
  for (const error of errors) {
    const field = Object.keys(fields).find((name) => error.includes(name));
    const target = field === undefined ? undefined : fields[field];
    if (target === undefined) {
      general.push(error);
    } else {
      show(target, error, 'error');
    }
  }
  if (general.length > 0) {
    show(status, general.join(' '), 'error');
  }
}

/** Runs one request at a time per form: the button stays disabled until the answer, so a double click sends once. */
async function whileBusy(form: HTMLFormElement, work: () => Promise<void>): Promise<void> {
  const button = form.querySelector('button[type="submit"]');
  if (!(button instanceof HTMLButtonElement) || button.disabled) {
    return;
  }
  button.disabled = true;
  form.setAttribute('aria-busy', 'true');
  try {
    await work();
  } finally {
    button.disabled = false;
    form.removeAttribute('aria-busy');
  }
}

function cell(row: HTMLTableRowElement, value: string): void {
  row.insertCell().textContent = value;
}

function renderSubscriptions(items: SubscriptionResponse[]): void {
  listBody.replaceChildren();
  for (const s of items) {
    const row = listBody.insertRow();
    cell(row, s.repository_name);
    cell(row, s.confirmed ? text.confirmedYes : text.confirmedNo);
    cell(row, s.last_seen_tag ?? text.noTag);
    cell(row, new Date(s.created_at).toLocaleString('uk-UA'));
  }
  listTable.hidden = items.length === 0;
}

keyForm.addEventListener('submit', (event) => {
  event.preventDefault();
  const key = keyInput.value.trim();
  if (key === '') {
    return;
  }
  sessionStorage.setItem(keyStorage, key);
  keyInput.value = '';
  renderKey();
});

keyForget.addEventListener('click', forgetKey);

subscribeForm.addEventListener('submit', (event) => {
  event.preventDefault();
  void whileBusy(subscribeForm, async () => {
    clear(subscribeStatus, subscribeEmailError, subscribeRepositoryError);
    const result = await subscribe(storedKey(), {
      email: subscribeEmail.value.trim(),
      repository: subscribeRepository.value.trim(),
    });
    if (result.kind === 'ok') {
      show(subscribeStatus, text.subscribed, 'ok');
      subscribeForm.reset();
    } else if (result.kind === 'error' && result.status === 400 && result.body.errors !== undefined) {
      showValidationErrors(
        result.body.errors,
        { email: subscribeEmailError, repository: subscribeRepositoryError },
        subscribeStatus,
      );
    } else {
      show(subscribeStatus, failureText(result), 'error');
    }
  });
});

listForm.addEventListener('submit', (event) => {
  event.preventDefault();
  void whileBusy(listForm, async () => {
    clear(listStatus, listEmailError);
    const result = await listSubscriptions(storedKey(), listEmail.value.trim());
    if (result.kind === 'ok') {
      renderSubscriptions(result.body.subscriptions);
      if (result.body.total === 0) {
        show(listStatus, text.noSubscriptions, 'ok');
      }
    } else {
      renderSubscriptions([]);
      if (result.kind === 'error' && result.status === 400 && result.body.errors !== undefined) {
        showValidationErrors(result.body.errors, { email: listEmailError }, listStatus);
      } else {
        show(listStatus, failureText(result), 'error');
      }
    }
  });
});

renderKey();
