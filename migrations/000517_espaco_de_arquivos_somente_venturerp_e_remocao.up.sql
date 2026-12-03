-- Espaço para arquivos (VADM0300): o limite é contrato com a VentureERP, não
-- configuração do cliente; o cliente vê o uso e libera espaço removendo o
-- conteúdo de revisões obsoletas que nenhuma OF usa.

-- ── 1. Limites: alterados só pela VentureERP (deploy/production/limite-arquivos.sh)
-- Não há mais rota de alteração na API: quem grava é o script, direto no banco,
-- sem usuário do ERP. As faixas que o domínio conferia passam a valer no banco.
ALTER TABLE arquivo_parametros ALTER COLUMN updated_by DROP NOT NULL;
ALTER TABLE arquivo_parametros ADD COLUMN alterado_por VARCHAR(120);
ALTER TABLE arquivo_parametros ADD COLUMN observacao   VARCHAR(500);
ALTER TABLE arquivo_parametros
    ADD CONSTRAINT arquivo_parametros_faixas CHECK (
        cota_bytes BETWEEN 104857600 AND 10995116277760          -- 100 MB a 10 TB
        AND tamanho_maximo BETWEEN 1048576 AND 4294967296);      -- 1 MB a 4 GB
ALTER TABLE arquivo_parametros
    ADD CONSTRAINT arquivo_parametros_autor CHECK (updated_by IS NOT NULL OR alterado_por IS NOT NULL);

COMMENT ON TABLE arquivo_parametros IS
    'Cota e tamanho máximo de arquivo por empresa, definidos pela VentureERP (limite-arquivos.sh). Sem linha valem os padrões do domínio.';

-- ── 2. Conteúdo removido ───────────────────────────────────────────────────────
-- O vínculo da revisão com o arquivo continua (código, revisão, nome, tamanho,
-- sha256 e quem aprovou ficam no histórico); só o conteúdo sai do disco.
ALTER TABLE quality_document_revision_files
    ADD COLUMN conteudo_removido_em     TIMESTAMPTZ,
    ADD COLUMN conteudo_removido_por    UUID REFERENCES users(id),
    ADD COLUMN conteudo_removido_motivo VARCHAR(500),
    ADD CONSTRAINT quality_doc_rev_files_remocao CHECK (
        (conteudo_removido_em IS NULL AND conteudo_removido_por IS NULL AND conteudo_removido_motivo IS NULL)
        OR (conteudo_removido_em IS NOT NULL AND conteudo_removido_por IS NOT NULL
            AND length(btrim(conteudo_removido_motivo)) >= 5));

-- O arquivo fica sem conteúdo quando nenhum vínculo vivo o usa mais.
ALTER TABLE arquivos
    ADD COLUMN conteudo_removido_em  TIMESTAMPTZ,
    ADD COLUMN conteudo_removido_por UUID REFERENCES users(id);

-- A revisão aprovada continua sem mudar de arquivos. A única alteração aceita é
-- marcar o conteúdo como removido, e só em revisão OBSOLETA que nenhuma OF usa
-- (a OF guarda a revisão congelada na liberação e a mostra no posto). A trava
-- vale para qualquer caminho, não só para a tela.
CREATE OR REPLACE FUNCTION quality_document_revision_files_congelados() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    v_rev    BIGINT := COALESCE(NEW.revision_id, OLD.revision_id);
    v_status TEXT;
BEGIN
    SELECT status INTO v_status FROM quality_document_revisions WHERE id = v_rev;
    -- Revisão já apagada (rascunho descartado em cascata): deixa passar.
    IF v_status IS NULL OR v_status = 'RASCUNHO' THEN
        RETURN COALESCE(NEW, OLD);
    END IF;
    IF TG_OP = 'UPDATE'
       AND NEW.revision_id = OLD.revision_id AND NEW.arquivo_id = OLD.arquivo_id
       AND NEW.ordem = OLD.ordem AND NEW.enterprise_id = OLD.enterprise_id
       AND OLD.conteudo_removido_em IS NULL AND NEW.conteudo_removido_em IS NOT NULL THEN
        IF v_status <> 'OBSOLETA' THEN
            RAISE EXCEPTION 'só o conteúdo de revisão obsoleta pode ser removido (esta está %)', lower(v_status);
        END IF;
        IF EXISTS (SELECT 1 FROM production_order_documents d WHERE d.revision_id = OLD.revision_id) THEN
            RAISE EXCEPTION 'esta revisão está em uma ordem de produção e o conteúdo não pode ser removido';
        END IF;
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'os arquivos de uma revisão aprovada não mudam: crie uma nova revisão';
END $$;

-- Conteúdo marcado como removido não volta a ser marcado como presente.
CREATE FUNCTION arquivos_conteudo_removido_definitivo() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.conteudo_removido_em IS NOT NULL AND NEW.conteudo_removido_em IS NULL THEN
        RAISE EXCEPTION 'conteúdo removido não volta: envie o arquivo de novo';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER trg_arquivos_conteudo_removido_definitivo
    BEFORE UPDATE ON arquivos FOR EACH ROW EXECUTE FUNCTION arquivos_conteudo_removido_definitivo();

-- Vínculo novo (rascunho) não aponta para arquivo sem conteúdo. A remoção trava
-- a linha do arquivo (FOR UPDATE) antes de decidir: um vínculo criado ao mesmo
-- tempo ou entra antes (e a remoção vê o uso) ou espera e cai aqui.
-- FOR SHARE: se a remoção do arquivo está em andamento (ela trava a linha com
-- FOR UPDATE), o vínculo espera ela terminar e lê a versão nova da linha. Sem a
-- trava, a leitura usa a foto anterior e o vínculo nasceria apontando para um
-- conteúdo que já saiu do disco.
CREATE FUNCTION quality_doc_rev_files_conteudo_presente() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    v_removido TIMESTAMPTZ;
BEGIN
    SELECT a.conteudo_removido_em INTO v_removido
      FROM arquivos a WHERE a.id = NEW.arquivo_id FOR SHARE;
    IF v_removido IS NOT NULL THEN
        RAISE EXCEPTION 'o conteúdo deste arquivo foi removido: envie o arquivo de novo';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER trg_quality_doc_rev_files_conteudo_presente
    BEFORE INSERT ON quality_document_revision_files
    FOR EACH ROW EXECUTE FUNCTION quality_doc_rev_files_conteudo_presente();

-- arquivo_conteudo_em_uso: true quando algum vínculo VIVO (conteúdo não
-- removido) usa o arquivo. Diferente de arquivo_em_uso (que inclui os vínculos
-- removidos, para a varredura não apagar a linha que o histórico referencia).
-- Cada tabela nova que guarda arquivo_id entra nas duas funções.
CREATE FUNCTION arquivo_conteudo_em_uso(p_arquivo UUID) RETURNS boolean LANGUAGE sql STABLE AS $$
    SELECT EXISTS (SELECT 1 FROM quality_document_revision_files
                   WHERE arquivo_id = p_arquivo AND conteudo_removido_em IS NULL)
$$;

CREATE INDEX idx_production_order_documents_revisao ON production_order_documents (revision_id);
