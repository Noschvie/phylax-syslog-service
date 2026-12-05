// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Delete host functionality for the Hosts page
document.addEventListener('DOMContentLoaded', function() {
	const deleteButtons = document.querySelectorAll('.delete-host-btn');
	
	deleteButtons.forEach(button => {
		button.addEventListener('click', function(e) {
			e.preventDefault();
			
			const hostname = this.dataset.hostname;
			const messageCount = this.dataset.messageCount;
			const firstSeen = this.dataset.firstSeen;
			const lastSeen = this.dataset.lastSeen;
			
			// Show delete dialog
			showDeleteDialog(hostname, messageCount, firstSeen, lastSeen);
		});
	});
	
	function showDeleteDialog(hostname, messageCount, firstSeen, lastSeen) {
		// Create dialog if it doesn't exist
		let dialog = document.getElementById('delete-host-dialog');
		if (!dialog) {
			dialog = createDeleteDialog();
			document.body.appendChild(dialog);
		}
		
		// Update dialog content
		document.getElementById('form-hostname').value = hostname;
		document.getElementById('confirm-hostname').value = '';
		document.getElementById('confirm-hostname').placeholder = hostname;
		document.getElementById('delete-confirm-btn').disabled = true;
		
		dialog.showModal();
	}
	
	function createDeleteDialog() {
		const dialog = document.createElement('dialog');
		dialog.id = 'delete-host-dialog';
		dialog.className = 'delete-dialog';
		dialog.innerHTML = `
			<div class="dialog-content">
				<h2>Delete Host</h2>
				<form id="delete-host-form" method="POST" action="/api/delete-host">
					<input type="hidden" name="csrf_token" value="${getCsrfToken()}" />
					<input type="hidden" name="hostname" id="form-hostname" value="" />
					
					<fieldset>
						<legend>What do you want to do?</legend>
						<label>
							<input type="radio" name="variant" value="deleteMessages" checked />
							Delete messages (host stays in list with 0 messages; its counts in the daily chart are kept)
						</label>
						<label>
							<input type="radio" name="variant" value="removeHost" />
							Remove host completely (and all its messages; its counts are also removed from the daily chart history)
						</label>
					</fieldset>
					
					<div class="warning-box" role="alert">
						<strong>Warning:</strong>
						<p id="delete-warning">
							This action cannot be undone. All log files on disk (current and rotated/compressed) will be deleted.
							The host will reappear automatically if it continues to send messages.
						</p>
					</div>
					
					<div class="confirm-box">
						<label for="confirm-hostname">
							Type the hostname to confirm:
							<input type="text" id="confirm-hostname" autocomplete="off" />
						</label>
					</div>
					
					<div class="dialog-buttons">
						<button type="button" class="secondary">Cancel</button>
						<button type="submit" id="delete-confirm-btn" class="danger" disabled>Delete</button>
					</div>
				</form>
			</div>
		`;
		
		const form = dialog.querySelector('#delete-host-form');
		const confirmInput = dialog.querySelector('#confirm-hostname');
		const confirmBtn = dialog.querySelector('#delete-confirm-btn');
		const hostnameInput = dialog.querySelector('#form-hostname');
		const cancelBtn = dialog.querySelector('[type="button"].secondary');
		
		function updateConfirmButton() {
			const expectedHostname = hostnameInput.value.trim();
			const enteredHostname = confirmInput.value.trim();
			confirmBtn.disabled = expectedHostname === '' || enteredHostname !== expectedHostname;
		}
		
		confirmInput.addEventListener('input', updateConfirmButton);
		
		cancelBtn.addEventListener('click', () => dialog.close());
		
		form.addEventListener('submit', async function(e) {
			e.preventDefault();
			
			const formData = new FormData(form);
			confirmBtn.disabled = true;
			const originalText = confirmBtn.textContent;
			confirmBtn.textContent = 'Deleting...';
			
			try {
				const response = await fetch(form.action, {
					method: 'POST',
					body: formData
				});
				
				if (!response.ok) {
					const text = await response.text();
					alert('Delete failed: ' + text);
					confirmBtn.disabled = false;
					confirmBtn.textContent = originalText;
					return;
				}
				
				const result = await response.json();
				alert(`Deleted ${result.deletedMessages} messages, ${result.deletedFiles} files and ${result.deletedHistoryRows || 0} history rows in ${result.durationMs}ms.`);
				dialog.close();
				location.reload();
			} catch (error) {
				alert('Delete failed: ' + error.message);
				confirmBtn.disabled = false;
				confirmBtn.textContent = originalText;
			}
		});
		
		dialog.addEventListener('keydown', function(e) {
			if (e.key === 'Escape') {
				dialog.close();
			}
		});
		
		return dialog;
	}
	
	function getCsrfToken() {
		// Find CSRF token from the page (usually in a meta tag or form)
		const metaTag = document.querySelector('meta[name="csrf-token"]');
		if (metaTag) {
			return metaTag.getAttribute('content');
		}
		
		const input = document.querySelector('input[name="csrf_token"]');
		if (input) {
			return input.value;
		}
		
		return '';
	}
});
