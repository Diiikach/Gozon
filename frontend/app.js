const API_BASE = '/api/v1';
let ws = null;

// Notification system
function showNotification(message, type = 'info') {
    const container = document.getElementById('notifications');
    const notification = document.createElement('div');
    notification.className = `notification ${type}`;
    notification.textContent = message;
    container.appendChild(notification);
    
    setTimeout(() => {
        notification.style.animation = 'slideIn 0.3s reverse';
        setTimeout(() => notification.remove(), 300);
    }, 4000);
}

function showInfo(elementId, message, type = 'info') {
    const element = document.getElementById(elementId);
    element.className = `info-box ${type}`;
    element.textContent = message;
    element.classList.remove('hidden');
}

function getUserId() {
    return document.getElementById('userId').value.trim();
}

// Account operations
async function createAccount() {
    const userId = getUserId();
    if (!userId) {
        showNotification('Введите User ID', 'error');
        return;
    }
    
    try {
        const response = await fetch(`${API_BASE}/accounts`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ user_id: userId })
        });
        
        const data = await response.json();
        
        if (response.ok) {
            showInfo('accountInfo', `✅ Аккаунт создан: ${data.account.id}`, 'success');
            showNotification('Аккаунт успешно создан!', 'success');
            document.getElementById('currentBalance').textContent = data.account.balance;
            connectWebSocket(userId);
        } else {
            showInfo('accountInfo', `❌ Ошибка: ${data.error}`, 'error');
            showNotification(data.error, 'error');
        }
    } catch (error) {
        showInfo('accountInfo', `❌ Ошибка сети: ${error.message}`, 'error');
        showNotification('Ошибка подключения к серверу', 'error');
    }
}

async function getBalance() {
    const userId = getUserId();
    if (!userId) {
        showNotification('Введите User ID', 'error');
        return;
    }
    
    try {
        const response = await fetch(`${API_BASE}/accounts/${userId}/balance`);
        const data = await response.json();
        
        if (response.ok) {
            document.getElementById('currentBalance').textContent = data.balance;
            showInfo('accountInfo', `💰 Баланс: ${data.balance} ₽`, 'success');
            connectWebSocket(userId);
        } else {
            showInfo('accountInfo', `❌ ${data.error}`, 'error');
        }
    } catch (error) {
        showInfo('accountInfo', `❌ Ошибка: ${error.message}`, 'error');
    }
}

async function deposit() {
    const userId = getUserId();
    const amount = parseInt(document.getElementById('depositAmount').value);
    
    if (!userId) {
        showNotification('Введите User ID', 'error');
        return;
    }
    
    if (!amount || amount <= 0) {
        showNotification('Введите корректную сумму', 'error');
        return;
    }
    
    try {
        const response = await fetch(`${API_BASE}/accounts/deposit`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ user_id: userId, amount: amount })
        });
        
        const data = await response.json();
        
        if (response.ok) {
            document.getElementById('currentBalance').textContent = data.account.balance;
            showInfo('depositInfo', `✅ Пополнено на ${amount} ₽`, 'success');
            showNotification(`Баланс пополнен на ${amount} ₽`, 'success');
        } else {
            showInfo('depositInfo', `❌ ${data.error}`, 'error');
            showNotification(data.error, 'error');
        }
    } catch (error) {
        showInfo('depositInfo', `❌ ${error.message}`, 'error');
    }
}

// Order operations
async function createOrder() {
    const userId = getUserId();
    const amount = parseInt(document.getElementById('orderAmount').value);
    
    if (!userId) {
        showNotification('Введите User ID', 'error');
        return;
    }
    
    if (!amount || amount <= 0) {
        showNotification('Введите корректную сумму заказа', 'error');
        return;
    }
    
    try {
        const response = await fetch(`${API_BASE}/orders`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ user_id: userId, amount: amount })
        });
        
        const data = await response.json();
        
        if (response.ok) {
            showInfo('orderInfo', `✅ Заказ создан: ${data.order.id}\nСтатус: ${data.order.status}`, 'success');
            showNotification(`Заказ на ${amount} ₽ создан! Ожидайте обработки...`, 'success');
            
            // Poll for order status
            pollOrderStatus(data.order.id);
        } else {
            showInfo('orderInfo', `❌ ${data.error}`, 'error');
            showNotification(data.error, 'error');
        }
    } catch (error) {
        showInfo('orderInfo', `❌ ${error.message}`, 'error');
    }
}

async function pollOrderStatus(orderId) {
    let attempts = 0;
    const maxAttempts = 10;
    
    const poll = async () => {
        attempts++;
        try {
            const response = await fetch(`${API_BASE}/orders/${orderId}`);
            const data = await response.json();
            
            if (data.order.status !== 'pending') {
                if (data.order.status === 'paid') {
                    showNotification(`✅ Заказ ${orderId.slice(0, 8)}... оплачен!`, 'success');
                } else if (data.order.status === 'failed') {
                    showNotification(`❌ Заказ ${orderId.slice(0, 8)}... отклонён`, 'error');
                }
                getOrders();
                getBalance();
                return;
            }
            
            if (attempts < maxAttempts) {
                setTimeout(poll, 1000);
            }
        } catch (error) {
            console.error('Poll error:', error);
        }
    };
    
    setTimeout(poll, 1000);
}

async function getOrders() {
    const userId = getUserId();
    if (!userId) {
        showNotification('Введите User ID', 'error');
        return;
    }
    
    try {
        const response = await fetch(`${API_BASE}/orders/user/${userId}`);
        const data = await response.json();
        
        const ordersList = document.getElementById('ordersList');
        
        if (response.ok && data.orders && data.orders.length > 0) {
            ordersList.innerHTML = data.orders.map(order => `
                <div class="order-item">
                    <div>
                        <div class="order-id">${order.id}</div>
                        <div class="order-amount">${order.amount} ₽</div>
                    </div>
                    <div class="order-status status-${order.status}">${getStatusText(order.status)}</div>
                </div>
            `).join('');
        } else {
            ordersList.innerHTML = '<p class="empty-state">Заказов пока нет</p>';
        }
    } catch (error) {
        showNotification('Ошибка загрузки заказов', 'error');
    }
}

function getStatusText(status) {
    const statuses = {
        'pending': 'Обработка',
        'paid': 'Оплачен',
        'failed': 'Отклонён'
    };
    return statuses[status] || status;
}

// WebSocket for real-time updates
function connectWebSocket(userId) {
    if (ws) {
        ws.close();
    }
    
    const wsProtocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const wsUrl = `${wsProtocol}//${window.location.host}/ws?user_id=${userId}`;
    
    try {
        ws = new WebSocket(wsUrl);
        
        ws.onopen = () => {
            document.getElementById('wsIndicator').className = 'indicator connected';
            document.getElementById('wsStatus').textContent = 'WebSocket: Подключен';
        };
        
        ws.onmessage = (event) => {
            try {
                const data = JSON.parse(event.data);
                handleWebSocketMessage(data);
            } catch (e) {
                console.log('WS message:', event.data);
            }
        };
        
        ws.onclose = () => {
            document.getElementById('wsIndicator').className = 'indicator disconnected';
            document.getElementById('wsStatus').textContent = 'WebSocket: Отключен';
        };
        
        ws.onerror = (error) => {
            console.log('WebSocket error (this is normal if WS not implemented)');
        };
    } catch (e) {
        console.log('WebSocket not available');
    }
}

function handleWebSocketMessage(data) {
    if (data.type === 'order_status_changed') {
        showNotification(`Заказ ${data.order_id.slice(0, 8)}... изменил статус: ${getStatusText(data.status)}`, 
            data.status === 'paid' ? 'success' : 'error');
        getOrders();
        getBalance();
    } else if (data.type === 'balance_updated') {
        document.getElementById('currentBalance').textContent = data.balance;
        showNotification(`Баланс обновлён: ${data.balance} ₽`, 'info');
    }
}

// Initialize
document.addEventListener('DOMContentLoaded', () => {
    const savedUserId = localStorage.getItem('gozon_user_id');
    if (savedUserId) {
        document.getElementById('userId').value = savedUserId;
    }
    
    document.getElementById('userId').addEventListener('change', (e) => {
        localStorage.setItem('gozon_user_id', e.target.value);
    });
});
