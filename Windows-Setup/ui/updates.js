'use strict';

const updateButton = byId('update-action');
const updateStatus = byId('update-status');
let updateAvailable = '';
let updateWorking = false;
let channelConfigured;

function showUpdateStatus(message, tone = '') {
  updateStatus.textContent = message;
  updateStatus.dataset.tone = tone;
}

async function checkForUpdates(manual) {
  if (updateWorking) return;
  updateWorking = true;
  updateButton.disabled = true;
  if (manual) showUpdateStatus('Checking for updates…');
  try {
    const response = await fetch('api/update', {cache: 'no-store'});
    if (!response.ok) throw new Error((await response.text()).trim());
    const update = await response.json();
    channelConfigured = update.configured;
    updateAvailable = update.available ? update.latest : '';
    updateButton.textContent = updateAvailable ? 'Install update' : 'Check for updates';
    updateButton.classList.toggle('primary', Boolean(updateAvailable));
    updateButton.classList.toggle('secondary', !updateAvailable);
    if (updateAvailable) {
      showUpdateStatus(`Version ${updateAvailable} available`, 'ready');
    } else if (manual) {
      showUpdateStatus(update.configured ? 'Cursor++ Setup is up to date.' : 'This build has no update channel.', update.configured ? '' : 'error');
    }
  } catch (error) {
    if (manual) showUpdateStatus(error.message, 'error');
  } finally {
    updateWorking = false;
    updateButton.disabled = false;
  }
}

async function installUpdate() {
  if (updateWorking) return;
  if (pending || snapshot?.busy || gatewayBusy) {
    showUpdateStatus('Wait for the current task to finish, then try again.', 'error');
    return;
  }
  updateWorking = true;
  updateButton.disabled = true;
  byId('show-gateways').disabled = true;
  showUpdateStatus(`Downloading version ${updateAvailable}…`);
  try {
    const response = await fetch('api/update/install', {
      method: 'POST',
      headers: {'Content-Type': 'application/json', 'X-Setup-Request': '1'},
      body: JSON.stringify({version: updateAvailable}),
    });
    if (!response.ok) throw new Error((await response.text()).trim());
    showUpdateStatus('Restarting Cursor++ Setup…', 'ready');
  } catch (error) {
    showUpdateStatus(error.message, 'error');
    updateAvailable = '';
    updateButton.textContent = 'Check for updates';
    updateButton.classList.replace('primary', 'secondary');
    updateWorking = false;
    updateButton.disabled = false;
    byId('show-gateways').disabled = false;
  }
}

updateButton.addEventListener('click', () => {
  if (updateAvailable) installUpdate();
  else checkForUpdates(true);
});
checkForUpdates(false);
setInterval(() => {
  if (channelConfigured !== false && !document.hidden) checkForUpdates(false);
}, 60 * 60 * 1000);
