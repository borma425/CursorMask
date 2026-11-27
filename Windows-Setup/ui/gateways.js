'use strict';

const gatewayPanel = byId('gateways-panel');
const gatewayForm = byId('gateway-form');
const gatewayFields = gatewayForm.elements;
const gatewayList = byId('gateway-list');
const gatewayFeedback = byId('gateway-feedback');
const gatewayAdvanced = byId('gateway-advanced');
let editingGateway = '';
let gatewayBusy = false;
const gatewayTypes = {
  anthropic: 'Anthropic',
  google: 'Google',
  openai: 'OpenAI',
  azure: 'Azure OpenAI',
  bedrock: 'AWS Bedrock',
};

function showGatewayFeedback(message, tone = 'success') {
  gatewayFeedback.textContent = message;
  gatewayFeedback.dataset.tone = tone;
  gatewayFeedback.hidden = !message;
}

function switchPanel(showGateways) {
  gatewayPanel.hidden = !showGateways;
  byId('setup-panel').hidden = showGateways;
  byId('show-gateways').setAttribute('aria-pressed', String(showGateways));
  byId('show-setup').setAttribute('aria-pressed', String(!showGateways));
  if (showGateways && !gatewayBusy) loadGateways();
  if (!showGateways && !gatewayBusy) closeGatewayForm();
}

async function gatewayRequest(path, changes) {
  const options = changes ? {
    method: 'POST',
    headers: {'Content-Type': 'application/json', 'X-Setup-Request': '1'},
    body: JSON.stringify(changes),
  } : {cache: 'no-store'};
  const response = await fetch('api/gateways' + path, options);
  if (!response.ok) throw new Error((await response.text()).trim());
  return response.json();
}

function element(tag, content, classes) {
  const item = document.createElement(tag);
  if (content) item.textContent = content;
  if (classes) item.className = classes;
  return item;
}

function gatewayButton(label, action) {
  const button = element('button', label, 'button secondary');
  button.type = 'button';
  button.addEventListener('click', action);
  return button;
}

function displayGateways(gateways) {
  if (!gateways.length) {
    gatewayList.replaceChildren(element('p', 'No API gateways saved yet. Choose Add gateway to connect a provider.', 'gateway-empty'));
    return;
  }
  const entries = gateways.map(gateway => {
    const row = element('article', '', 'gateway-entry');
    const title = element('div', '', 'gateway-entry-heading');
    title.append(
      element('h3', gateway.name || 'Unnamed gateway'),
      element('span', gatewayTypes[gateway.provider], 'chip busy'),
      element('p', gateway.base_url || 'Base URL unavailable'),
    );
    const models = element('details', '', 'gateway-models');
    const count = gateway.models.length;
    models.append(element('summary', count + (count === 1 ? ' model' : ' models')));
    if (count) {
      const list = element('ul');
      list.append(...gateway.models.map(name => element('li', name)));
      models.append(list);
    } else {
      models.append(element('p', 'Use Refresh models to fetch the catalog.'));
    }
    const controls = element('div', '', 'gateway-actions');
    controls.append(
      gatewayButton('Edit', () => openGatewayForm(gateway)),
      gatewayButton('Refresh models', () => synchronizeGateway('/refresh', {id: gateway.id})),
    );
    row.append(title, models, controls);
    return row;
  });
  gatewayList.replaceChildren(...entries);
}

async function loadGateways() {
  try {
    displayGateways(await gatewayRequest(''));
  } catch (error) {
    showGatewayFeedback(error.message, 'error');
  }
}

function displayProviderFields() {
  const provider = gatewayFields.provider.value;
  const azure = provider === 'azure';
  const bedrock = provider === 'bedrock';
  const hint = byId('provider-hint');
  byId('azure-deployment').hidden = !azure;
  gatewayFields.deployment.required = azure;
  byId('gateway-key-label').textContent = bedrock ? 'Bedrock API key' : 'API key';
  gatewayAdvanced.hidden = provider === 'anthropic' || provider === 'google';
  hint.hidden = !azure && !bedrock;
  hint.textContent = azure ? 'Enter your Azure resource URL and deployment name.' : 'Use the Bedrock Mantle URL for your region and a Bedrock API key.';
}

function openGatewayForm(gateway) {
  if (gatewayBusy) return;
  editingGateway = gateway ? gateway.id : '';
  gatewayForm.reset();
  byId('gateway-form-title').textContent = gateway ? 'Edit gateway' : 'Add gateway';
  gatewayFields.name.value = gateway?.name || '';
  gatewayFields.baseURL.value = gateway?.base_url || '';
  gatewayFields.provider.value = gateway?.provider || 'auto';
  gatewayFields.deployment.value = gateway?.deployment || '';
  gatewayFields.type.value = gateway?.type?.startsWith('openai-') ? gateway.type : 'auto';
  gatewayAdvanced.open = false;
  displayProviderFields();
  gatewayFields.apiKey.required = !gateway?.has_key;
  byId('gateway-key-hint').textContent = gateway?.has_key ?
    'Leave the key blank to keep it. Enter a key if you change the base URL.' :
    'The key is saved in your local Cursor++ settings.';
  gatewayForm.hidden = false;
  showGatewayFeedback('');
  gatewayFields.name.focus();
}

function closeGatewayForm() {
  gatewayForm.reset();
  gatewayForm.hidden = true;
  editingGateway = '';
}

async function synchronizeGateway(path, changes) {
  if (gatewayBusy) return;
  gatewayBusy = true;
  for (const control of gatewayPanel.querySelectorAll('input, select, button')) control.disabled = true;
  showGatewayFeedback('Checking the gateway and fetching its models…', 'progress');
  let chooseAPIType = false;
  try {
    const result = await gatewayRequest(path, changes);
    if (result.needs_api_type) {
      gatewayFields.baseURL.value = result.base_url;
      chooseAPIType = true;
      gatewayAdvanced.open = true;
      const found = result.found + (result.found === 1 ? ' model' : ' models');
      showGatewayFeedback(`Found ${found}. Choose the API format listed by your provider, then save.`, 'progress');
      return;
    }
    if (path === '/save') closeGatewayForm();
    const messages = [];
    if (result.added) messages.push(result.added + (result.added === 1 ? ' model added' : ' models added'));
    if (result.renamed) messages.push(result.renamed + (result.renamed === 1 ? ' model name updated' : ' model names updated'));
    showGatewayFeedback(messages.length ? messages.join(' · ') + '.' :
      (path === '/save' ? 'Gateway saved. ' : '') + 'Model list is up to date.');
    await loadGateways();
  } catch (error) {
    showGatewayFeedback(error.message + (path === '/save' ? ' Your settings were not changed.' : ''), 'error');
  } finally {
    gatewayBusy = false;
    for (const control of gatewayPanel.querySelectorAll('input, select, button')) control.disabled = false;
    if (chooseAPIType) gatewayFields.type.focus();
  }
}

gatewayForm.addEventListener('submit', event => {
  event.preventDefault();
  synchronizeGateway('/save', {
    id: editingGateway,
    name: gatewayFields.name.value,
    type: gatewayFields.type.value,
    provider: gatewayFields.provider.value,
    deployment: gatewayFields.provider.value === 'azure' ? gatewayFields.deployment.value : '',
    baseURL: gatewayFields.baseURL.value,
    apiKey: gatewayFields.apiKey.value,
  });
});

gatewayFields.provider.addEventListener('change', () => {
  gatewayFields.type.value = 'auto';
  gatewayAdvanced.open = false;
  displayProviderFields();
});

byId('show-setup').addEventListener('click', () => switchPanel(false));
byId('show-gateways').addEventListener('click', () => switchPanel(true));
byId('new-gateway').addEventListener('click', () => openGatewayForm());
byId('cancel-gateway').addEventListener('click', () => {
  closeGatewayForm();
  byId('new-gateway').focus();
});
byId('reload-gateways').addEventListener('click', () => {
  showGatewayFeedback('');
  loadGateways();
});
