# Arquitetura do Lumen

> Documento fictício, criado para testar a base de conhecimento do agente-ai.

## Visão geral

O Lumen é dividido em quatro serviços:

| Serviço | Linguagem | Responsabilidade |
|---|---|---|
| `agenda-api` | Go | agendamentos, horários e confirmações |
| `tutor-web` | TypeScript (Next.js) | site onde o tutor do animal marca a consulta |
| `notifica` | Go | envio de lembretes por WhatsApp e e-mail |
| `relatorios` | Python | relatórios mensais para as clínicas |

Os serviços conversam entre si por eventos publicados no **NATS**. O banco principal é
PostgreSQL 16, e cada serviço tem o seu próprio schema.

## Lembretes de consulta

O serviço `notifica` envia dois lembretes para cada consulta:

1. **48 horas antes**, por e-mail, com o link para remarcar.
2. **3 horas antes**, por WhatsApp, pedindo confirmação ("Responda 1 para confirmar").

Se o tutor não confirmar até 1 hora antes, a clínica recebe um alerta no painel para ligar para ele.
Esse fluxo reduziu as faltas em consultas de 18% para 7% em 2024.

## Deploy

- O deploy é feito pelo GitHub Actions a cada merge na branch `main`.
- Os serviços rodam no Kubernetes (cluster `lumen-prod`, região `sa-east-1`).
- Mudanças no banco usam migrações com a ferramenta **goose**, e nenhuma migração pode apagar
  colunas na mesma versão em que deixam de ser usadas: a remoção acontece só na versão seguinte.

## Incidente de março de 2025

No dia 12 de março de 2025 o `notifica` enviou lembretes duplicados por cerca de 40 minutos.
A causa foi um consumidor do NATS reiniciado sem a configuração de *durable name*, que
reprocessou mensagens antigas. A correção foi tornar o envio idempotente: cada lembrete
agora tem um ID único e o serviço ignora IDs já enviados.
