import * as React from 'react';
import { Helmet } from 'react-helmet';
import { PageSection } from '@patternfly/react-core';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import helpContent from '../docs/help.md';
import './styles.css';

const HelpPage: React.FC = () => (
  <>
    <Helmet>
      <title>MaaS Client - Help</title>
    </Helmet>
    <PageSection>
      <div className="maas-client__markdown">
        <ReactMarkdown remarkPlugins={[remarkGfm]}>{helpContent}</ReactMarkdown>
      </div>
    </PageSection>
  </>
);

export default HelpPage;
