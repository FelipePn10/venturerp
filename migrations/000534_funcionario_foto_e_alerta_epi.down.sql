DELETE FROM notification_alerts WHERE event_key = 'RH_EPI_TROCA_VENCIDA';
DELETE FROM notification_outbox WHERE event_key = 'RH_EPI_TROCA_VENCIDA';
DELETE FROM enterprise_notification_subscriptions WHERE event_key = 'RH_EPI_TROCA_VENCIDA';
DELETE FROM notification_event_catalog WHERE event_key = 'RH_EPI_TROCA_VENCIDA';
DROP TABLE IF EXISTS employee_photos;
