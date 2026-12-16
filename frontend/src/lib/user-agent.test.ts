import { expect, it } from 'vitest';
import { deviceName } from './user-agent.js';

it('names the browser and the system', () => {
	const chrome =
		'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140 Safari/537.36';
	expect(deviceName(chrome)).toBe('Chrome · macOS');
	expect(deviceName(`${chrome} Edg/140`)).toBe('Edge · macOS');
	expect(
		deviceName(
			'Mozilla/5.0 (iPhone; CPU iPhone OS 19_0 like Mac OS X) AppleWebKit/605 Version/19.0 Mobile Safari/604.1'
		)
	).toBe('Safari · iPhone');
	expect(deviceName('')).toBeNull();
});
